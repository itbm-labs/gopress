import { Link, router } from '@inertiajs/react';
import { Pencil, Plus, Search, Trash2 } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import AdminLayout from '@/layouts/AdminLayout';
import type { Paginator, Post } from '@/types/cms';

interface PostsIndexProps {
    posts: Paginator<Post>;
    filters: {
        type: string;
        status: string;
        search: string;
    };
    postTypes: Array<{ slug: string; label: string }>;
}

const STATUS_TABS = [
    { value: 'all', label: 'All' },
    { value: 'publish', label: 'Published' },
    { value: 'draft', label: 'Drafts' },
    { value: 'pending', label: 'Pending Review' },
    { value: 'future', label: 'Scheduled' },
    { value: 'trash', label: 'Trash' },
];

const STATUS_BADGE: Record<string, string> = {
    publish: 'bg-emerald-50 text-emerald-700 border-emerald-200',
    draft: 'bg-slate-100 text-slate-700 border-slate-200',
    pending: 'bg-amber-50 text-amber-800 border-amber-200',
    future: 'bg-sky-50 text-sky-700 border-sky-200',
    private: 'bg-purple-50 text-purple-700 border-purple-200',
    trash: 'bg-rose-50 text-rose-700 border-rose-200',
};

export default function PostsIndex({ posts, filters, postTypes }: PostsIndexProps) {
    const activeType = filters.type || 'post';
    const activeStatus = filters.status || 'all';
    const [searchQuery, setSearchQuery] = useState(filters.search || '');

    const currentTypeLabel = postTypes.find((pt) => pt.slug === activeType)?.label ?? activeType;

    const navigate = (next: Partial<typeof filters>) => {
        router.get(
            '/admin/posts',
            {
                type: next.type ?? activeType,
                status: next.status ?? activeStatus,
                search: next.search ?? searchQuery,
            },
            { preserveState: true, replace: true },
        );
    };

    const handleSearch = (e: FormEvent) => {
        e.preventDefault();
        navigate({ search: searchQuery });
    };

    const handleDelete = (post: Post) => {
        const msg =
            post.status === 'trash'
                ? `Permanently delete "${post.title}"? This cannot be undone.`
                : `Move "${post.title}" to trash?`;
        if (!window.confirm(msg)) return;
        router.delete(`/admin/posts/${post.id}`);
    };

    return (
        <AdminLayout
            title={currentTypeLabel}
            subtitle={`${posts.total} total entries`}
            actions={
                <Link
                    href={`/admin/posts/create?type=${encodeURIComponent(activeType)}`}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-brand-600 px-3.5 py-2 text-xs font-semibold text-white shadow-xs transition hover:bg-brand-700"
                >
                    <Plus className="h-4 w-4" />
                    Add New
                </Link>
            }
        >
            {/* Post Type Switcher (Core + Plugin CPTs) */}
            <div className="mb-4 flex flex-wrap items-center gap-2">
                {postTypes.map((pt) => (
                    <button
                        key={pt.slug}
                        type="button"
                        onClick={() => navigate({ type: pt.slug, status: 'all' })}
                        className={`rounded-lg px-3 py-1.5 text-xs font-semibold transition ${
                            activeType === pt.slug
                                ? 'bg-slate-900 text-white'
                                : 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-100'
                        }`}
                    >
                        {pt.label}
                    </button>
                ))}
            </div>

            <div className="rounded-xl border border-slate-200 bg-white shadow-2xs">
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-4 py-3">
                    <div className="flex flex-wrap items-center gap-1">
                        {STATUS_TABS.map((tab) => (
                            <button
                                key={tab.value}
                                type="button"
                                onClick={() => navigate({ status: tab.value })}
                                className={`rounded-md px-2.5 py-1 text-xs font-medium transition ${
                                    activeStatus === tab.value
                                        ? 'bg-brand-50 text-brand-700'
                                        : 'text-slate-600 hover:bg-slate-100'
                                }`}
                            >
                                {tab.label}
                            </button>
                        ))}
                    </div>

                    <form onSubmit={handleSearch} className="relative flex items-center">
                        <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-slate-400" />
                        <input
                            type="search"
                            value={searchQuery}
                            onChange={(e) => setSearchQuery(e.target.value)}
                            placeholder="Search titles..."
                            className="w-56 rounded-lg border border-slate-200 py-1.5 pr-3 pl-8 text-xs outline-none focus:border-brand-500"
                        />
                    </form>
                </div>

                <div className="overflow-x-auto">
                    <table className="w-full text-left text-sm">
                        <thead className="border-b border-slate-100 bg-slate-50/70 text-[11px] font-semibold tracking-wider text-slate-500 uppercase">
                            <tr>
                                <th className="px-4 py-2.5">Title & Slug</th>
                                <th className="px-4 py-2.5">Status</th>
                                <th className="px-4 py-2.5">Author</th>
                                <th className="px-4 py-2.5">Terms</th>
                                <th className="px-4 py-2.5 text-right">Actions</th>
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-slate-100">
                            {posts.data.length === 0 ? (
                                <tr>
                                    <td colSpan={5} className="px-4 py-10 text-center text-sm text-slate-500">
                                        No entries match this filter.
                                    </td>
                                </tr>
                            ) : (
                                posts.data.map((post) => (
                                    <tr key={post.id} className="hover:bg-slate-50/60">
                                        <td className="px-4 py-3">
                                            <Link
                                                href={`/admin/posts/${post.id}/edit`}
                                                className="font-medium text-slate-900 hover:text-brand-600"
                                            >
                                                {post.title}
                                            </Link>
                                            <div className="font-mono text-[11px] text-slate-400">/{post.slug}/</div>
                                        </td>
                                        <td className="px-4 py-3">
                                            <span
                                                className={`inline-flex rounded-full border px-2.5 py-0.5 font-mono text-[11px] font-medium ${
                                                    STATUS_BADGE[post.status] ??
                                                    'border-slate-200 bg-slate-100 text-slate-700'
                                                }`}
                                            >
                                                {post.status}
                                            </span>
                                        </td>
                                        <td className="px-4 py-3 text-xs text-slate-600">
                                            {post.author?.name || `#${post.author_id}`}
                                        </td>
                                        <td className="px-4 py-3">
                                            <div className="flex flex-wrap gap-1">
                                                {(post.terms ?? []).slice(0, 3).map((t) => (
                                                    <span
                                                        key={t.id}
                                                        className="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-600"
                                                    >
                                                        {t.name}
                                                    </span>
                                                ))}
                                            </div>
                                        </td>
                                        <td className="px-4 py-3 text-right">
                                            <div className="inline-flex items-center gap-1">
                                                <Link
                                                    href={`/admin/posts/${post.id}/edit`}
                                                    className="rounded-md p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-900"
                                                    title="Edit"
                                                >
                                                    <Pencil className="h-4 w-4" />
                                                </Link>
                                                <button
                                                    type="button"
                                                    onClick={() => handleDelete(post)}
                                                    className="rounded-md p-1.5 text-slate-500 hover:bg-rose-50 hover:text-rose-600"
                                                    title={
                                                        post.status === 'trash' ? 'Delete permanently' : 'Move to trash'
                                                    }
                                                >
                                                    <Trash2 className="h-4 w-4" />
                                                </button>
                                            </div>
                                        </td>
                                    </tr>
                                ))
                            )}
                        </tbody>
                    </table>
                </div>

                {posts.last_page > 1 && (
                    <div className="flex items-center justify-between border-t border-slate-100 px-4 py-3 text-xs text-slate-600">
                        <span>
                            Page {posts.current_page} of {posts.last_page}
                        </span>
                        <div className="flex items-center gap-2">
                            {posts.prev_page_url && (
                                <Link
                                    href={posts.prev_page_url}
                                    className="rounded-md border border-slate-200 px-3 py-1 hover:bg-slate-50"
                                >
                                    Previous
                                </Link>
                            )}
                            {posts.next_page_url && (
                                <Link
                                    href={posts.next_page_url}
                                    className="rounded-md border border-slate-200 px-3 py-1 hover:bg-slate-50"
                                >
                                    Next
                                </Link>
                            )}
                        </div>
                    </div>
                )}
            </div>
        </AdminLayout>
    );
}
