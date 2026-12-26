import { Link, router, usePage } from '@inertiajs/react';
import {
    AlertTriangle,
    ArrowDown,
    ArrowLeft,
    ArrowUp,
    Check,
    Copy,
    History,
    Image as ImageIcon,
    Lock,
    Plug,
    Plus,
    RotateCcw,
    Save,
    Search,
    Settings2,
    Trash2,
    Unlock,
    X,
} from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import AdminLayout from '@/layouts/AdminLayout';
import {
    metaStr,
    type BlockDefinition,
    type BlockNode,
    type JsonObject,
    type Post,
    type PostLockState,
    type PostRevision,
    type PostSEO,
    type SharedProps,
    type Taxonomy,
} from '@/types/cms';

interface EditorProps {
    post: Post;
    postLock?: PostLockState;
    blockCatalog: BlockDefinition[];
    taxonomies: Taxonomy[];
    media: Post[];
    revisions: PostRevision[];
    selectedTermIDs: number[];
}

interface PostFormPayload {
    post_type: string;
    status: string;
    title: string;
    slug: string;
    excerpt: string;
    content_blocks: BlockNode[];
    meta: JsonObject;
    seo: PostSEO;
    template: string;
    comment_status: string;
    featured_media_id: number | null;
    published_at: string;
    term_ids: number[];
}

function makeInstanceId(): string {
    return `blk_${Math.random().toString(36).slice(2, 10)}`;
}

function toLocalDateTimeValue(iso?: string | null): string {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}T${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}`;
}

function getCookie(name: string): string {
    const match = document.cookie.match(new RegExp(`(?:^|; )${name}=([^;]*)`));
    return match ? decodeURIComponent(match[1]) : '';
}

/** Sends a background request that must not go through an Inertia visit. */
function postJSON(url: string, body: object, init: RequestInit = {}): Promise<Response> {
    return fetch(url, {
        ...init,
        method: 'POST',
        headers: {
            'Content-Type': 'application/json',
            'X-XSRF-TOKEN': getCookie('XSRF-TOKEN'),
            Accept: 'application/json',
        },
        body: JSON.stringify(body),
    });
}

export default function Editor({
    post,
    postLock,
    blockCatalog,
    taxonomies,
    media,
    revisions,
    selectedTermIDs,
}: EditorProps) {
    const { auth } = usePage<SharedProps>().props;
    const isNew = !post.id || post.id === 0;
    const canPublish = (auth?.capabilities ?? []).includes('publish_posts');

    const [data, setPayload] = useState<PostFormPayload>(() => ({
        post_type: post.post_type || 'post',
        status: post.status || 'draft',
        title: post.title || '',
        slug: post.slug || '',
        excerpt: post.excerpt || '',
        content_blocks: Array.isArray(post.content_blocks) ? post.content_blocks : [],
        meta: post.meta ?? {},
        seo: post.seo ?? {},
        template: post.template || '',
        comment_status: post.comment_status || 'open',
        featured_media_id: post.featured_media_id ?? null,
        published_at: toLocalDateTimeValue(post.published_at),
        term_ids: selectedTermIDs ?? [],
    }));
    const [isDirty, setIsDirty] = useState(false);
    const [processing, setProcessing] = useState(false);
    const [errors, setErrors] = useState<Record<string, string>>({});

    const setData = <K extends keyof PostFormPayload>(key: K, value: PostFormPayload[K]) => {
        setIsDirty(true);
        setPayload((prev) => ({ ...prev, [key]: value }));
    };

    const form = { data, setData, isDirty, processing, errors };

    const [inspectorTab, setInspectorTab] = useState<'document' | 'seo' | 'revisions'>('document');
    const [inserterOpen, setInserterOpen] = useState(false);
    const [inserterSearch, setInserterSearch] = useState('');
    const [mediaPickerBlockId, setMediaPickerBlockId] = useState<string | null>(null);
    const [autosaveStatus, setAutosaveStatus] = useState<string>('');
    const [lockBannerDismissed, setLockBannerDismissed] = useState(false);

    const lockedByOther = Boolean(
        !isNew && postLock?.locked_by && auth?.user && postLock.locked_by !== auth.user.id && !lockBannerDismissed,
    );

    // Periodic background autosave for existing posts when form is dirty.
    const dirtyRef = useRef(false);
    dirtyRef.current = isDirty;
    const payloadRef = useRef(data);
    payloadRef.current = data;

    useEffect(() => {
        if (isNew) return;
        const interval = window.setInterval(async () => {
            if (!dirtyRef.current) return;
            try {
                const res = await postJSON(`/admin/posts/${post.id}/autosave`, {
                    title: payloadRef.current.title,
                    excerpt: payloadRef.current.excerpt,
                    content_blocks: payloadRef.current.content_blocks,
                });
                if (res.ok) {
                    setAutosaveStatus(`Autosaved ${new Date().toLocaleTimeString()}`);
                }
            } catch {
                // Ignore transient network errors during background autosave.
            }
        }, 30000);

        return () => {
            window.clearInterval(interval);
            // Release lock best-effort on unmount.
            postJSON(`/admin/posts/${post.id}/lock`, { release: true }, { keepalive: true }).catch(() => {});
        };
    }, [isNew, post.id]);

    const groupedCatalog = useMemo(() => {
        const q = inserterSearch.trim().toLowerCase();
        const groups: Record<string, BlockDefinition[]> = {};
        for (const def of blockCatalog) {
            if (
                q &&
                !def.title.toLowerCase().includes(q) &&
                !def.type.toLowerCase().includes(q) &&
                !def.description.toLowerCase().includes(q)
            ) {
                continue;
            }
            const cat = def.category || 'other';
            if (!groups[cat]) groups[cat] = [];
            groups[cat].push(def);
        }
        return groups;
    }, [blockCatalog, inserterSearch]);

    const addBlock = (def: BlockDefinition) => {
        const node: BlockNode = {
            instance_id: makeInstanceId(),
            block_type: def.type,
            attributes: structuredClone(def.defaults ?? {}),
        };
        setData('content_blocks', [...data.content_blocks, node]);
        setInserterOpen(false);
    };

    const updateBlockAttr = (instanceId: string, patch: JsonObject) => {
        setData(
            'content_blocks',
            data.content_blocks.map((b) =>
                b.instance_id === instanceId ? { ...b, attributes: { ...b.attributes, ...patch } } : b,
            ),
        );
    };

    const replaceBlockAttrs = (instanceId: string, attrs: JsonObject) => {
        setData(
            'content_blocks',
            data.content_blocks.map((b) => (b.instance_id === instanceId ? { ...b, attributes: attrs } : b)),
        );
    };

    const moveBlock = (index: number, delta: -1 | 1) => {
        const list = [...data.content_blocks];
        const target = index + delta;
        if (target < 0 || target >= list.length) return;
        const [item] = list.splice(index, 1);
        list.splice(target, 0, item);
        setData('content_blocks', list);
    };

    const duplicateBlock = (index: number) => {
        const list = [...data.content_blocks];
        const clone: BlockNode = structuredClone(list[index]);
        clone.instance_id = makeInstanceId();
        list.splice(index + 1, 0, clone);
        setData('content_blocks', list);
    };

    const toggleBlockLock = (instanceId: string) => {
        setData(
            'content_blocks',
            data.content_blocks.map((b) => (b.instance_id === instanceId ? { ...b, locked: !b.locked } : b)),
        );
    };

    const removeBlock = (instanceId: string) => {
        setData(
            'content_blocks',
            data.content_blocks.filter((b) => b.instance_id !== instanceId),
        );
    };

    // The server decides these fields: it makes slugs unique, sets the publication date and
    // moves the status through the approval workflow. The page keeps its state across a
    // save, so copy them back. Otherwise the next save sends the old values again.
    const syncServerFields = (page: { props: object }) => {
        const saved = (page.props as EditorProps).post;
        if (!saved) return;
        setPayload((prev) => ({
            ...prev,
            status: saved.status,
            slug: saved.slug,
            published_at: toLocalDateTimeValue(saved.published_at),
        }));
    };

    const submitWithStatus = (overrideStatus?: string) => {
        const body = JSON.parse(JSON.stringify(overrideStatus ? { ...data, status: overrideStatus } : data)) as Record<
            string,
            never
        >;
        const options = {
            onStart: () => setProcessing(true),
            onFinish: () => setProcessing(false),
            onSuccess: (page: { props: object }) => {
                setIsDirty(false);
                setErrors({});
                syncServerFields(page);
            },
            onError: (errs: Record<string, string>) => setErrors(errs),
        };
        if (isNew) {
            router.post('/admin/posts', body, options);
        } else {
            router.put(`/admin/posts/${post.id}`, body, options);
        }
    };

    const handleTakeOverLock = async () => {
        await postJSON(`/admin/posts/${post.id}/lock`, { take_over: true });
        setLockBannerDismissed(true);
        router.reload({ only: ['postLock'] });
    };

    const handleApproval = (approved: boolean) => {
        router.post(`/admin/posts/${post.id}/approval`, { approved, notes: '' }, { onSuccess: syncServerFields });
    };

    const handleRestoreRevision = (revId: number) => {
        if (!window.confirm('Restore this revision as the current document content?')) return;
        router.post(`/admin/posts/${post.id}/revisions/${revId}/restore`, {}, { preserveState: false });
    };

    const toggleTerm = (termId: number) => {
        const current = form.data.term_ids;
        if (current.includes(termId)) {
            form.setData(
                'term_ids',
                current.filter((id) => id !== termId),
            );
        } else {
            form.setData('term_ids', [...current, termId]);
        }
    };

    const featuredAttachment = [...media, ...(post.featured_media ? [post.featured_media] : [])].find(
        (m) => m.id === form.data.featured_media_id,
    );

    return (
        <AdminLayout
            title={isNew ? `New ${form.data.post_type}` : `Edit ${form.data.post_type}`}
            subtitle={autosaveStatus || (isNew ? 'Unsaved draft' : `/${post.slug}/ · ${post.status}`)}
            fullBleed
            actions={
                <>
                    <Link
                        href={`/admin/posts?type=${encodeURIComponent(form.data.post_type)}`}
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                    >
                        <ArrowLeft className="h-3.5 w-3.5" />
                        Back
                    </Link>

                    <button
                        type="button"
                        onClick={() => setInserterOpen((v) => !v)}
                        className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-800 hover:bg-slate-50"
                    >
                        <Plus className="h-3.5 w-3.5 text-brand-600" />
                        Add Block
                    </button>

                    {!isNew && form.data.status === 'pending' && canPublish && (
                        <>
                            <button
                                type="button"
                                onClick={() => handleApproval(true)}
                                className="inline-flex items-center gap-1 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-emerald-700"
                            >
                                <Check className="h-3.5 w-3.5" />
                                Approve & Publish
                            </button>
                            <button
                                type="button"
                                onClick={() => handleApproval(false)}
                                className="inline-flex items-center gap-1 rounded-lg border border-amber-300 bg-amber-50 px-3 py-1.5 text-xs font-semibold text-amber-800 hover:bg-amber-100"
                            >
                                Return Draft
                            </button>
                        </>
                    )}

                    <button
                        type="button"
                        disabled={form.processing}
                        onClick={() => submitWithStatus('draft')}
                        className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-60"
                    >
                        <Save className="h-3.5 w-3.5" />
                        Save Draft
                    </button>

                    <button
                        type="button"
                        disabled={form.processing}
                        onClick={() =>
                            submitWithStatus(
                                form.data.status === 'future' ? 'future' : canPublish ? 'publish' : 'pending',
                            )
                        }
                        className="inline-flex items-center gap-1.5 rounded-lg bg-brand-600 px-3.5 py-1.5 text-xs font-semibold text-white shadow-xs transition hover:bg-brand-700 disabled:opacity-60"
                    >
                        {form.processing
                            ? 'Saving...'
                            : canPublish
                              ? form.data.status === 'publish'
                                  ? 'Update'
                                  : 'Publish'
                              : 'Submit for Review'}
                    </button>
                </>
            }
        >
            {lockedByOther && (
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-amber-200 bg-amber-50 px-6 py-3 text-xs text-amber-900">
                    <div className="flex items-center gap-2 font-medium">
                        <AlertTriangle className="h-4 w-4 text-amber-600" />
                        <span>{postLock?.locked_name || 'Another editor'} is currently editing this entry.</span>
                    </div>
                    <button
                        type="button"
                        onClick={handleTakeOverLock}
                        className="rounded-md bg-amber-600 px-3 py-1 font-semibold text-white hover:bg-amber-700"
                    >
                        Take Over Editing
                    </button>
                </div>
            )}

            <div className="grid min-h-[calc(100vh-65px)] lg:grid-cols-[1fr_340px]">
                {/* Center Block Canvas */}
                <div className="relative overflow-y-auto px-4 py-8 sm:px-10">
                    {/* Block Inserter Popover Drawer */}
                    {inserterOpen && (
                        <div className="mx-auto mb-6 max-w-3xl rounded-xl border border-brand-200 bg-white p-4 shadow-lg">
                            <div className="mb-3 flex items-center justify-between gap-2">
                                <div className="relative flex-1">
                                    <Search className="pointer-events-none absolute top-2 left-2.5 h-4 w-4 text-slate-400" />
                                    <input
                                        type="search"
                                        autoFocus
                                        value={inserterSearch}
                                        onChange={(e) => setInserterSearch(e.target.value)}
                                        placeholder="Search core and gRPC plugin blocks..."
                                        className="w-full rounded-lg border border-slate-200 py-1.5 pr-3 pl-8 text-xs outline-none focus:border-brand-500"
                                    />
                                </div>
                                <button
                                    type="button"
                                    onClick={() => setInserterOpen(false)}
                                    className="rounded-md p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
                                >
                                    <X className="h-4 w-4" />
                                </button>
                            </div>
                            <div className="max-h-72 space-y-4 overflow-y-auto pr-1">
                                {Object.entries(groupedCatalog).map(([category, defs]) => (
                                    <div key={category}>
                                        <div className="mb-1.5 text-[11px] font-semibold tracking-wider text-slate-400 uppercase">
                                            {category}
                                        </div>
                                        <div className="grid gap-2 sm:grid-cols-3">
                                            {defs.map((def) => (
                                                <button
                                                    key={def.type}
                                                    type="button"
                                                    onClick={() => addBlock(def)}
                                                    className="flex flex-col items-start rounded-lg border border-slate-200 p-2.5 text-left transition hover:border-brand-400 hover:bg-brand-50/40"
                                                >
                                                    <div className="flex w-full items-center justify-between gap-1">
                                                        <span className="text-xs font-semibold text-slate-900">
                                                            {def.title}
                                                        </span>
                                                        {def.dynamic && <Plug className="h-3 w-3 text-brand-600" />}
                                                    </div>
                                                    <span className="mt-0.5 line-clamp-2 text-[11px] text-slate-500">
                                                        {def.description}
                                                    </span>
                                                </button>
                                            ))}
                                        </div>
                                    </div>
                                ))}
                            </div>
                        </div>
                    )}

                    <div className="mx-auto max-w-3xl">
                        {/* Post Title */}
                        <input
                            type="text"
                            value={form.data.title}
                            onChange={(e) => form.setData('title', e.target.value)}
                            placeholder="Add title..."
                            className="w-full border-0 bg-transparent font-serif text-4xl font-semibold tracking-tight text-slate-900 placeholder-slate-300 outline-none"
                        />
                        {form.errors.title && <p className="mt-1 text-xs text-rose-600">{form.errors.title}</p>}

                        {/* Blocks List */}
                        <div className="mt-6 space-y-3">
                            {form.data.content_blocks.length === 0 ? (
                                <div className="rounded-xl border-2 border-dashed border-slate-200 bg-white p-10 text-center">
                                    <p className="text-sm font-medium text-slate-600">
                                        Start composing with Gutenberg-compatible blocks
                                    </p>
                                    <p className="mt-1 text-xs text-slate-400">
                                        Add paragraphs, headings, images, code snippets, or dynamic gRPC plugin blocks.
                                    </p>
                                    <div className="mt-4 flex flex-wrap justify-center gap-2">
                                        {blockCatalog.slice(0, 5).map((def) => (
                                            <button
                                                key={def.type}
                                                type="button"
                                                onClick={() => addBlock(def)}
                                                className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:border-brand-400 hover:bg-brand-50"
                                            >
                                                <Plus className="h-3 w-3" />
                                                {def.title}
                                            </button>
                                        ))}
                                    </div>
                                </div>
                            ) : (
                                form.data.content_blocks.map((block, index) => (
                                    <BlockCard
                                        key={block.instance_id}
                                        block={block}
                                        index={index}
                                        total={form.data.content_blocks.length}
                                        onUpdate={(patch) => updateBlockAttr(block.instance_id, patch)}
                                        onReplaceAttrs={(attrs) => replaceBlockAttrs(block.instance_id, attrs)}
                                        onMove={(delta) => moveBlock(index, delta)}
                                        onDuplicate={() => duplicateBlock(index)}
                                        onToggleLock={() => toggleBlockLock(block.instance_id)}
                                        onRemove={() => removeBlock(block.instance_id)}
                                        onOpenMediaPicker={() => setMediaPickerBlockId(block.instance_id)}
                                    />
                                ))
                            )}
                        </div>

                        <div className="mt-4 flex justify-center">
                            <button
                                type="button"
                                onClick={() => setInserterOpen(true)}
                                className="inline-flex items-center gap-1.5 rounded-full border border-slate-200 bg-white px-4 py-1.5 text-xs font-medium text-slate-600 shadow-2xs transition hover:border-brand-400 hover:text-brand-700"
                            >
                                <Plus className="h-3.5 w-3.5" />
                                Insert Block
                            </button>
                        </div>
                    </div>
                </div>

                {/* Right Inspector Sidebar */}
                <aside className="border-t border-slate-200 bg-white lg:border-t-0 lg:border-l">
                    <div className="grid grid-cols-3 border-b border-slate-200 text-xs font-semibold">
                        <button
                            type="button"
                            onClick={() => setInspectorTab('document')}
                            className={`flex items-center justify-center gap-1 py-3 ${
                                inspectorTab === 'document'
                                    ? 'border-b-2 border-brand-600 text-brand-700'
                                    : 'text-slate-500 hover:text-slate-800'
                            }`}
                        >
                            <Settings2 className="h-3.5 w-3.5" />
                            Document
                        </button>
                        <button
                            type="button"
                            onClick={() => setInspectorTab('seo')}
                            className={`py-3 ${
                                inspectorTab === 'seo'
                                    ? 'border-b-2 border-brand-600 text-brand-700'
                                    : 'text-slate-500 hover:text-slate-800'
                            }`}
                        >
                            SEO
                        </button>
                        <button
                            type="button"
                            onClick={() => setInspectorTab('revisions')}
                            className={`flex items-center justify-center gap-1 py-3 ${
                                inspectorTab === 'revisions'
                                    ? 'border-b-2 border-brand-600 text-brand-700'
                                    : 'text-slate-500 hover:text-slate-800'
                            }`}
                        >
                            <History className="h-3.5 w-3.5" />
                            Revisions ({revisions.length})
                        </button>
                    </div>

                    <div className="space-y-5 p-4 text-xs">
                        {inspectorTab === 'document' && (
                            <>
                                <div>
                                    <label className="mb-1 block font-semibold text-slate-700">Status</label>
                                    <select
                                        value={form.data.status}
                                        onChange={(e) => form.setData('status', e.target.value)}
                                        className="w-full rounded-lg border border-slate-200 px-2.5 py-2 text-xs"
                                    >
                                        <option value="draft">Draft</option>
                                        <option value="pending">Pending Review</option>
                                        {canPublish && <option value="publish">Published</option>}
                                        {canPublish && <option value="future">Scheduled</option>}
                                        <option value="private">Private</option>
                                    </select>
                                </div>

                                <div>
                                    <label className="mb-1 block font-semibold text-slate-700">URL Slug</label>
                                    <input
                                        type="text"
                                        value={form.data.slug}
                                        onChange={(e) => form.setData('slug', e.target.value)}
                                        placeholder="auto-generated-from-title"
                                        className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono text-xs"
                                    />
                                </div>

                                <div>
                                    <label className="mb-1 block font-semibold text-slate-700">
                                        Publish / Schedule Date (UTC)
                                    </label>
                                    <input
                                        type="datetime-local"
                                        value={form.data.published_at}
                                        onChange={(e) => form.setData('published_at', e.target.value)}
                                        className="w-full rounded-lg border border-slate-200 px-2.5 py-2 text-xs"
                                    />
                                    {form.errors.published_at && (
                                        <p className="mt-1 text-xs text-rose-600">{form.errors.published_at}</p>
                                    )}
                                </div>

                                <div>
                                    <label className="mb-1 block font-semibold text-slate-700">Excerpt</label>
                                    <textarea
                                        rows={3}
                                        value={form.data.excerpt}
                                        onChange={(e) => form.setData('excerpt', e.target.value)}
                                        placeholder="Short summary for archives and RSS feeds..."
                                        className="w-full rounded-lg border border-slate-200 px-2.5 py-2 text-xs"
                                    />
                                </div>

                                {/* Featured Image */}
                                <div>
                                    <label className="mb-1.5 block font-semibold text-slate-700">Featured Image</label>
                                    {featuredAttachment ? (
                                        <div className="overflow-hidden rounded-lg border border-slate-200">
                                            <img
                                                src={metaStr(featuredAttachment.meta, 'url')}
                                                alt={featuredAttachment.title}
                                                className="h-32 w-full object-cover"
                                            />
                                            <div className="flex items-center justify-between px-2.5 py-1.5">
                                                <span className="truncate text-[11px] font-medium">
                                                    {featuredAttachment.title}
                                                </span>
                                                <button
                                                    type="button"
                                                    onClick={() => form.setData('featured_media_id', null)}
                                                    className="text-rose-600 hover:underline"
                                                >
                                                    Remove
                                                </button>
                                            </div>
                                        </div>
                                    ) : (
                                        <button
                                            type="button"
                                            onClick={() => setMediaPickerBlockId('featured')}
                                            className="flex w-full items-center justify-center gap-1.5 rounded-lg border border-dashed border-slate-300 py-4 text-slate-500 hover:border-brand-400 hover:text-brand-600"
                                        >
                                            <ImageIcon className="h-4 w-4" />
                                            Select Featured Image
                                        </button>
                                    )}
                                </div>

                                {/* Taxonomies */}
                                {taxonomies.map((tax) => (
                                    <div key={tax.id}>
                                        <div className="mb-1.5 font-semibold text-slate-700">{tax.label}</div>
                                        <div className="max-h-36 space-y-1 overflow-y-auto rounded-lg border border-slate-200 p-2.5">
                                            {(tax.terms ?? []).length === 0 ? (
                                                <span className="text-slate-400">No terms yet.</span>
                                            ) : (
                                                (tax.terms ?? []).map((term) => (
                                                    <label
                                                        key={term.id}
                                                        className="flex items-center gap-2 text-slate-700"
                                                    >
                                                        <input
                                                            type="checkbox"
                                                            checked={form.data.term_ids.includes(term.id)}
                                                            onChange={() => toggleTerm(term.id)}
                                                            className="rounded border-slate-300 text-brand-600"
                                                        />
                                                        <span>{term.name}</span>
                                                    </label>
                                                ))
                                            )}
                                        </div>
                                    </div>
                                ))}

                                <div className="grid grid-cols-2 gap-3">
                                    <div>
                                        <label className="mb-1 block font-semibold text-slate-700">Template</label>
                                        <input
                                            type="text"
                                            value={form.data.template}
                                            onChange={(e) => form.setData('template', e.target.value)}
                                            placeholder="default"
                                            className="w-full rounded-lg border border-slate-200 px-2 py-1.5 font-mono text-xs"
                                        />
                                    </div>
                                    <div>
                                        <label className="mb-1 block font-semibold text-slate-700">Comments</label>
                                        <select
                                            value={form.data.comment_status}
                                            onChange={(e) => form.setData('comment_status', e.target.value)}
                                            className="w-full rounded-lg border border-slate-200 px-2 py-1.5 text-xs"
                                        >
                                            <option value="open">Open</option>
                                            <option value="closed">Closed</option>
                                        </select>
                                    </div>
                                </div>
                            </>
                        )}

                        {inspectorTab === 'seo' && (
                            <>
                                <div>
                                    <label className="mb-1 block font-semibold text-slate-700">SEO Title</label>
                                    <input
                                        type="text"
                                        value={form.data.seo.title || ''}
                                        onChange={(e) =>
                                            form.setData('seo', {
                                                ...form.data.seo,
                                                title: e.target.value,
                                            })
                                        }
                                        placeholder={form.data.title || 'Custom meta title'}
                                        className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                                    />
                                </div>
                                <div>
                                    <label className="mb-1 block font-semibold text-slate-700">Meta Description</label>
                                    <textarea
                                        rows={3}
                                        value={form.data.seo.description || ''}
                                        onChange={(e) =>
                                            form.setData('seo', {
                                                ...form.data.seo,
                                                description: e.target.value,
                                            })
                                        }
                                        className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                                    />
                                </div>
                                <div>
                                    <label className="mb-1 block font-semibold text-slate-700">Canonical URL</label>
                                    <input
                                        type="url"
                                        value={form.data.seo.canonical || ''}
                                        onChange={(e) =>
                                            form.setData('seo', {
                                                ...form.data.seo,
                                                canonical: e.target.value,
                                            })
                                        }
                                        placeholder="https://..."
                                        className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono"
                                    />
                                </div>
                                <div>
                                    <label className="mb-1 block font-semibold text-slate-700">
                                        OpenGraph Image URL
                                    </label>
                                    <input
                                        type="text"
                                        value={form.data.seo.og_image || ''}
                                        onChange={(e) =>
                                            form.setData('seo', {
                                                ...form.data.seo,
                                                og_image: e.target.value,
                                            })
                                        }
                                        className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono"
                                    />
                                </div>
                                <div>
                                    <label className="mb-1 block font-semibold text-slate-700">
                                        JSON-LD Schema Type
                                    </label>
                                    <select
                                        value={form.data.seo.schema_type || 'Article'}
                                        onChange={(e) =>
                                            form.setData('seo', {
                                                ...form.data.seo,
                                                schema_type: e.target.value,
                                            })
                                        }
                                        className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                                    >
                                        <option value="Article">Article</option>
                                        <option value="BlogPosting">BlogPosting</option>
                                        <option value="NewsArticle">NewsArticle</option>
                                        <option value="WebPage">WebPage</option>
                                    </select>
                                </div>
                                <label className="flex items-center gap-2 font-medium text-slate-700">
                                    <input
                                        type="checkbox"
                                        checked={Boolean(form.data.seo.noindex)}
                                        onChange={(e) =>
                                            form.setData('seo', {
                                                ...form.data.seo,
                                                noindex: e.target.checked,
                                            })
                                        }
                                        className="rounded border-slate-300 text-brand-600"
                                    />
                                    Discourage search engines (`noindex`)
                                </label>
                            </>
                        )}

                        {inspectorTab === 'revisions' && (
                            <div className="space-y-2.5">
                                {revisions.length === 0 ? (
                                    <p className="text-slate-500">
                                        Revisions are automatically captured on every save and autosave.
                                    </p>
                                ) : (
                                    revisions.map((rev) => (
                                        <div key={rev.id} className="rounded-lg border border-slate-200 p-3">
                                            <div className="flex items-center justify-between gap-2">
                                                <span className="font-semibold text-slate-900">
                                                    {rev.author?.name || `User #${rev.author_id}`}
                                                </span>
                                                {rev.is_autosave && (
                                                    <span className="rounded bg-amber-50 px-1.5 py-0.5 font-mono text-[10px] text-amber-700">
                                                        autosave
                                                    </span>
                                                )}
                                            </div>
                                            <div className="mt-0.5 truncate text-[11px] text-slate-500">
                                                {rev.title}
                                            </div>
                                            <div className="mt-2 flex items-center justify-between text-[11px] text-slate-400">
                                                <span>{new Date(rev.created_at).toLocaleString()}</span>
                                                <button
                                                    type="button"
                                                    onClick={() => handleRestoreRevision(rev.id)}
                                                    className="inline-flex items-center gap-1 font-semibold text-brand-600 hover:text-brand-700"
                                                >
                                                    <RotateCcw className="h-3 w-3" />
                                                    Restore
                                                </button>
                                            </div>
                                        </div>
                                    ))
                                )}
                            </div>
                        )}
                    </div>
                </aside>
            </div>

            {/* Media Picker Modal */}
            {mediaPickerBlockId && (
                <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/50 p-4">
                    <div className="w-full max-w-2xl rounded-2xl bg-white shadow-xl">
                        <div className="flex items-center justify-between border-b border-slate-200 px-5 py-3.5">
                            <h3 className="text-sm font-semibold text-slate-900">Select from Media Library</h3>
                            <button
                                type="button"
                                onClick={() => setMediaPickerBlockId(null)}
                                className="rounded p-1 text-slate-400 hover:bg-slate-100"
                            >
                                <X className="h-4 w-4" />
                            </button>
                        </div>
                        <div className="grid max-h-96 grid-cols-3 gap-3 overflow-y-auto p-5 sm:grid-cols-4">
                            {media.length === 0 ? (
                                <p className="col-span-full py-8 text-center text-xs text-slate-500">
                                    No uploaded media yet. Upload assets in Media Library first.
                                </p>
                            ) : (
                                media.map((att) => {
                                    const url = metaStr(att.meta, 'url');
                                    return (
                                        <button
                                            key={att.id}
                                            type="button"
                                            onClick={() => {
                                                if (mediaPickerBlockId === 'featured') {
                                                    form.setData('featured_media_id', att.id);
                                                } else {
                                                    updateBlockAttr(mediaPickerBlockId, {
                                                        url,
                                                        alt: metaStr(att.meta, 'alt_text', att.title),
                                                    });
                                                }
                                                setMediaPickerBlockId(null);
                                            }}
                                            className="overflow-hidden rounded-lg border border-slate-200 text-left transition hover:border-brand-500"
                                        >
                                            <img src={url} alt={att.title} className="h-24 w-full object-cover" />
                                            <div className="truncate px-2 py-1 text-[11px] font-medium text-slate-700">
                                                {att.title}
                                            </div>
                                        </button>
                                    );
                                })
                            )}
                        </div>
                    </div>
                </div>
            )}
        </AdminLayout>
    );
}

function BlockCard({
    block,
    index,
    total,
    onUpdate,
    onReplaceAttrs,
    onMove,
    onDuplicate,
    onToggleLock,
    onRemove,
    onOpenMediaPicker,
}: {
    block: BlockNode;
    index: number;
    total: number;
    onUpdate: (patch: JsonObject) => void;
    onReplaceAttrs: (attrs: JsonObject) => void;
    onMove: (delta: -1 | 1) => void;
    onDuplicate: () => void;
    onToggleLock: () => void;
    onRemove: () => void;
    onOpenMediaPicker: () => void;
}) {
    const attrs = block.attributes ?? {};
    const str = (key: string) => (typeof attrs[key] === 'string' ? (attrs[key] as string) : '');
    const num = (key: string, fallback: number) => (typeof attrs[key] === 'number' ? (attrs[key] as number) : fallback);
    const isDynamic = !block.block_type.startsWith('core/');
    const [rawJson, setRawJson] = useState(() => JSON.stringify(attrs, null, 2));
    const [jsonErr, setJsonErr] = useState('');

    return (
        <div className="group rounded-xl border border-slate-200 bg-white shadow-2xs transition hover:border-slate-300">
            <div className="flex items-center justify-between border-b border-slate-100 bg-slate-50/60 px-3 py-1.5">
                <div className="flex items-center gap-2">
                    <span className="font-mono text-[11px] font-semibold text-slate-600">{block.block_type}</span>
                    {isDynamic && (
                        <span className="inline-flex items-center gap-1 rounded bg-brand-50 px-1.5 py-0.5 text-[10px] font-semibold text-brand-700">
                            <Plug className="h-2.5 w-2.5" />
                            gRPC Dynamic
                        </span>
                    )}
                </div>
                <div className="flex items-center gap-0.5 text-slate-400">
                    <button
                        type="button"
                        disabled={index === 0 || block.locked}
                        onClick={() => onMove(-1)}
                        className="rounded p-1 hover:bg-slate-200/70 hover:text-slate-700 disabled:opacity-30"
                        title="Move up"
                    >
                        <ArrowUp className="h-3.5 w-3.5" />
                    </button>
                    <button
                        type="button"
                        disabled={index === total - 1 || block.locked}
                        onClick={() => onMove(1)}
                        className="rounded p-1 hover:bg-slate-200/70 hover:text-slate-700 disabled:opacity-30"
                        title="Move down"
                    >
                        <ArrowDown className="h-3.5 w-3.5" />
                    </button>
                    <button
                        type="button"
                        onClick={onDuplicate}
                        className="rounded p-1 hover:bg-slate-200/70 hover:text-slate-700"
                        title="Duplicate block"
                    >
                        <Copy className="h-3.5 w-3.5" />
                    </button>
                    <button
                        type="button"
                        onClick={onToggleLock}
                        className="rounded p-1 hover:bg-slate-200/70 hover:text-slate-700"
                        title={block.locked ? 'Unlock block' : 'Lock block'}
                    >
                        {block.locked ? (
                            <Lock className="h-3.5 w-3.5 text-amber-600" />
                        ) : (
                            <Unlock className="h-3.5 w-3.5" />
                        )}
                    </button>
                    <button
                        type="button"
                        disabled={block.locked}
                        onClick={onRemove}
                        className="rounded p-1 hover:bg-rose-50 hover:text-rose-600 disabled:opacity-30"
                        title="Remove block"
                    >
                        <Trash2 className="h-3.5 w-3.5" />
                    </button>
                </div>
            </div>

            <div className="p-3.5">
                {block.block_type === 'core/paragraph' && (
                    <textarea
                        rows={3}
                        value={str('content')}
                        onChange={(e) => onUpdate({ content: e.target.value })}
                        placeholder="Write paragraph text..."
                        className="w-full resize-y border-0 bg-transparent font-serif text-base leading-relaxed text-slate-800 outline-none"
                    />
                )}

                {block.block_type === 'core/heading' && (
                    <div className="flex items-center gap-3">
                        <select
                            value={num('level', 2)}
                            onChange={(e) => onUpdate({ level: Number(e.target.value) })}
                            className="rounded-md border border-slate-200 px-2 py-1 font-mono text-xs"
                        >
                            {[1, 2, 3, 4, 5, 6].map((lvl) => (
                                <option key={lvl} value={lvl}>
                                    H{lvl}
                                </option>
                            ))}
                        </select>
                        <input
                            type="text"
                            value={str('content')}
                            onChange={(e) => onUpdate({ content: e.target.value })}
                            placeholder="Heading text..."
                            className="flex-1 border-0 bg-transparent font-serif text-xl font-semibold text-slate-900 outline-none"
                        />
                    </div>
                )}

                {block.block_type === 'core/quote' && (
                    <div className="space-y-2 border-l-4 border-brand-500 pl-3.5">
                        <textarea
                            rows={2}
                            value={str('content')}
                            onChange={(e) => onUpdate({ content: e.target.value })}
                            placeholder="Enter quote..."
                            className="w-full border-0 bg-transparent font-serif text-base italic text-slate-800 outline-none"
                        />
                        <input
                            type="text"
                            value={str('citation')}
                            onChange={(e) => onUpdate({ citation: e.target.value })}
                            placeholder="Citation (optional)"
                            className="w-full border-0 bg-transparent text-xs text-slate-500 outline-none"
                        />
                    </div>
                )}

                {block.block_type === 'core/code' && (
                    <div className="space-y-2">
                        <input
                            type="text"
                            value={str('language')}
                            onChange={(e) => onUpdate({ language: e.target.value })}
                            placeholder="Language (e.g. go, ts, bash)"
                            className="w-40 rounded border border-slate-200 px-2 py-1 font-mono text-xs"
                        />
                        <textarea
                            rows={5}
                            value={str('content')}
                            onChange={(e) => onUpdate({ content: e.target.value })}
                            placeholder="// Paste code..."
                            className="w-full rounded-lg bg-slate-950 p-3 font-mono text-xs text-slate-100 outline-none"
                        />
                    </div>
                )}

                {block.block_type === 'core/list' && (
                    <div className="space-y-2">
                        <label className="inline-flex items-center gap-2 text-xs text-slate-600">
                            <input
                                type="checkbox"
                                checked={Boolean(attrs.ordered)}
                                onChange={(e) => onUpdate({ ordered: e.target.checked })}
                            />
                            Ordered (numbered) list
                        </label>
                        <textarea
                            rows={4}
                            value={Array.isArray(attrs.items) ? (attrs.items as string[]).join('\n') : ''}
                            onChange={(e) => onUpdate({ items: e.target.value.split('\n') })}
                            placeholder="One list item per line..."
                            className="w-full rounded-lg border border-slate-200 p-2.5 text-sm outline-none"
                        />
                    </div>
                )}

                {block.block_type === 'core/image' && (
                    <div className="space-y-2.5">
                        {str('url') && (
                            <img
                                src={str('url')}
                                alt={str('alt')}
                                className="max-h-64 rounded-lg border border-slate-200 object-contain"
                            />
                        )}
                        <div className="flex gap-2">
                            <input
                                type="text"
                                value={str('url')}
                                onChange={(e) => onUpdate({ url: e.target.value })}
                                placeholder="Image URL or select from library..."
                                className="flex-1 rounded-lg border border-slate-200 px-2.5 py-1.5 font-mono text-xs"
                            />
                            <button
                                type="button"
                                onClick={onOpenMediaPicker}
                                className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100"
                            >
                                <ImageIcon className="h-3.5 w-3.5" />
                                Library
                            </button>
                        </div>
                        <div className="grid gap-2 sm:grid-cols-2">
                            <input
                                type="text"
                                value={str('alt')}
                                onChange={(e) => onUpdate({ alt: e.target.value })}
                                placeholder="Alt text"
                                className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs"
                            />
                            <input
                                type="text"
                                value={str('caption')}
                                onChange={(e) => onUpdate({ caption: e.target.value })}
                                placeholder="Caption (optional)"
                                className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs"
                            />
                        </div>
                    </div>
                )}

                {block.block_type === 'core/cover' && (
                    <div className="grid gap-2 sm:grid-cols-2">
                        <input
                            type="text"
                            value={str('title')}
                            onChange={(e) => onUpdate({ title: e.target.value })}
                            placeholder="Cover heading..."
                            className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs"
                        />
                        <input
                            type="text"
                            value={str('url')}
                            onChange={(e) => onUpdate({ url: e.target.value })}
                            placeholder="Background image URL"
                            className="rounded-lg border border-slate-200 px-2.5 py-1.5 font-mono text-xs"
                        />
                    </div>
                )}

                {block.block_type === 'core/button' && (
                    <div className="grid gap-2 sm:grid-cols-3">
                        <input
                            type="text"
                            value={str('text')}
                            onChange={(e) => onUpdate({ text: e.target.value })}
                            placeholder="Button text"
                            className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs"
                        />
                        <input
                            type="text"
                            value={str('url')}
                            onChange={(e) => onUpdate({ url: e.target.value })}
                            placeholder="https://..."
                            className="rounded-lg border border-slate-200 px-2.5 py-1.5 font-mono text-xs"
                        />
                        <select
                            value={str('style') || 'solid'}
                            onChange={(e) => onUpdate({ style: e.target.value })}
                            className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs"
                        >
                            <option value="solid">Solid</option>
                            <option value="outline">Outline</option>
                        </select>
                    </div>
                )}

                {block.block_type === 'core/separator' && <hr className="my-2 border-slate-300" />}

                {block.block_type === 'core/spacer' && (
                    <div className="flex items-center gap-3 text-xs text-slate-600">
                        <span>Height (px):</span>
                        <input
                            type="number"
                            min={8}
                            max={300}
                            value={num('height', 32)}
                            onChange={(e) => onUpdate({ height: Number(e.target.value) })}
                            className="w-24 rounded-lg border border-slate-200 px-2.5 py-1"
                        />
                    </div>
                )}

                {block.block_type === 'core/embed' && (
                    <div className="grid gap-2 sm:grid-cols-2">
                        <input
                            type="url"
                            value={str('url')}
                            onChange={(e) => onUpdate({ url: e.target.value })}
                            placeholder="Embed URL (YouTube, Vimeo, etc.)"
                            className="rounded-lg border border-slate-200 px-2.5 py-1.5 font-mono text-xs"
                        />
                        <input
                            type="text"
                            value={str('caption')}
                            onChange={(e) => onUpdate({ caption: e.target.value })}
                            placeholder="Caption (optional)"
                            className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs"
                        />
                    </div>
                )}

                {(block.block_type === 'core/html' || block.block_type === 'core/shortcode') && (
                    <textarea
                        rows={3}
                        value={str('content')}
                        onChange={(e) => onUpdate({ content: e.target.value })}
                        placeholder={
                            block.block_type === 'core/shortcode' ? '[gallery ids="1,2,3"]' : '<div>Custom HTML</div>'
                        }
                        className="w-full rounded-lg border border-slate-200 bg-slate-50 p-2.5 font-mono text-xs outline-none"
                    />
                )}

                {(isDynamic ||
                    block.block_type === 'core/table' ||
                    block.block_type === 'core/gallery' ||
                    block.block_type === 'core/columns' ||
                    block.block_type === 'core/group') && (
                    <div>
                        <label className="mb-1 block text-[11px] font-medium text-slate-500">
                            Block Attributes (JSON)
                        </label>
                        <textarea
                            rows={4}
                            value={rawJson}
                            onChange={(e) => {
                                const val = e.target.value;
                                setRawJson(val);
                                try {
                                    const parsed = JSON.parse(val) as JsonObject;
                                    setJsonErr('');
                                    onReplaceAttrs(parsed);
                                } catch {
                                    setJsonErr('Invalid JSON object');
                                }
                            }}
                            className="w-full rounded-lg border border-slate-200 bg-slate-50 p-2 font-mono text-xs outline-none"
                        />
                        {jsonErr && <p className="mt-1 text-[11px] text-rose-600">{jsonErr}</p>}
                    </div>
                )}
            </div>
        </div>
    );
}
