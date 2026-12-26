import { Link, router, useForm } from '@inertiajs/react';
import { Check, Image as ImageIcon, Trash2, Upload, X } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import AdminLayout from '@/layouts/AdminLayout';
import { megabytes } from '@/text';
import { metaStr, type Paginator, type Post } from '@/types/cms';

interface MediaIndexProps {
    media: Paginator<Post>;
    storage: { used_bytes: number; quota_mb: number };
}

export default function MediaIndex({ media, storage }: MediaIndexProps) {
    const uploadForm = useForm<{ file: File | null; title: string; alt_text: string }>({
        file: null,
        title: '',
        alt_text: '',
    });

    const [selected, setSelected] = useState<Post | null>(null);
    const editForm = useForm({ title: '', alt_text: '', excerpt: '' });

    const handleUpload = (e: FormEvent) => {
        e.preventDefault();
        if (!uploadForm.data.file) return;
        uploadForm.post('/admin/media', {
            forceFormData: true,
            onSuccess: () => uploadForm.reset(),
        });
    };

    const openEdit = (item: Post) => {
        setSelected(item);
        editForm.setData({
            title: item.title || '',
            alt_text: metaStr(item.meta, 'alt_text'),
            excerpt: item.excerpt || '',
        });
    };

    const handleUpdate = (e: FormEvent) => {
        e.preventDefault();
        if (!selected) return;
        editForm.patch(`/admin/media/${selected.id}`, {
            onSuccess: () => setSelected(null),
        });
    };

    const handleDelete = (item: Post) => {
        if (!window.confirm(`Delete "${item.title}" permanently from storage?`)) return;
        router.delete(`/admin/media/${item.id}`, {
            onSuccess: () => {
                if (selected?.id === item.id) setSelected(null);
            },
        });
    };

    return (
        <AdminLayout
            title="Media Library"
            subtitle={`${media.total} attachments · ${megabytes(storage.used_bytes)} of ${storage.quota_mb} MB used`}
        >
            <form onSubmit={handleUpload} className="mb-6 rounded-xl border border-slate-200 bg-white p-5 shadow-2xs">
                <h2 className="mb-3 text-sm font-semibold text-slate-900">Upload New Media</h2>
                <div className="grid gap-3 md:grid-cols-4">
                    <div className="md:col-span-2">
                        <input
                            type="file"
                            required
                            onChange={(e) => uploadForm.setData('file', e.target.files?.[0] ?? null)}
                            className="w-full rounded-lg border border-dashed border-slate-300 bg-slate-50 px-3 py-2 text-xs text-slate-700 file:mr-3 file:rounded-md file:border-0 file:bg-brand-600 file:px-2.5 file:py-1 file:text-xs file:font-semibold file:text-white"
                        />
                        {uploadForm.errors.file && (
                            <p className="mt-1 text-xs text-rose-600">{uploadForm.errors.file}</p>
                        )}
                    </div>
                    <input
                        type="text"
                        value={uploadForm.data.title}
                        onChange={(e) => uploadForm.setData('title', e.target.value)}
                        placeholder="Title (optional)"
                        className="rounded-lg border border-slate-200 px-3 py-2 text-xs"
                    />
                    <div className="flex gap-2">
                        <input
                            type="text"
                            value={uploadForm.data.alt_text}
                            onChange={(e) => uploadForm.setData('alt_text', e.target.value)}
                            placeholder="Alt text"
                            className="min-w-0 flex-1 rounded-lg border border-slate-200 px-3 py-2 text-xs"
                        />
                        <button
                            type="submit"
                            disabled={uploadForm.processing || !uploadForm.data.file}
                            className="inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-brand-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-brand-700 disabled:opacity-50"
                        >
                            <Upload className="h-3.5 w-3.5" />
                            Upload
                        </button>
                    </div>
                </div>
            </form>

            {media.data.length === 0 ? (
                <div className="rounded-xl border border-slate-200 bg-white py-14 text-center">
                    <ImageIcon className="mx-auto h-10 w-10 text-slate-300" />
                    <p className="mt-3 text-sm font-medium text-slate-600">No media files yet</p>
                    <p className="mt-1 text-xs text-slate-400">
                        Upload an image or file above to populate the Media Library.
                    </p>
                </div>
            ) : (
                <div className="grid gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
                    {media.data.map((item) => {
                        const url = metaStr(item.meta, 'url');
                        const color = metaStr(item.meta, 'dominant_color');
                        const isImage = item.mime_type?.startsWith('image/');
                        const width = item.meta?.width as number | undefined;
                        const height = item.meta?.height as number | undefined;
                        return (
                            <div
                                key={item.id}
                                className="group overflow-hidden rounded-xl border border-slate-200 bg-white shadow-2xs transition hover:border-brand-300"
                            >
                                <button
                                    type="button"
                                    onClick={() => openEdit(item)}
                                    className="relative block h-40 w-full bg-slate-100"
                                >
                                    {isImage && url ? (
                                        <img
                                            src={url}
                                            alt={metaStr(item.meta, 'alt_text', item.title)}
                                            className="h-full w-full object-cover"
                                        />
                                    ) : (
                                        <div className="flex h-full items-center justify-center font-mono text-xs text-slate-400">
                                            {item.mime_type || 'file'}
                                        </div>
                                    )}
                                    {color && (
                                        <span
                                            className="absolute right-2 bottom-2 h-4 w-4 rounded-full border border-white shadow-sm"
                                            style={{ backgroundColor: color }}
                                            title={`Dominant color: ${color}`}
                                        />
                                    )}
                                </button>
                                <div className="p-3">
                                    <div className="flex items-start justify-between gap-2">
                                        <div className="min-w-0">
                                            <div className="truncate text-xs font-semibold text-slate-900">
                                                {item.title}
                                            </div>
                                            <div className="mt-0.5 font-mono text-[11px] text-slate-400">
                                                {width && height ? `${width}×${height}` : item.mime_type}
                                            </div>
                                        </div>
                                        <button
                                            type="button"
                                            onClick={() => handleDelete(item)}
                                            className="rounded p-1 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                                            title="Delete attachment"
                                        >
                                            <Trash2 className="h-3.5 w-3.5" />
                                        </button>
                                    </div>
                                </div>
                            </div>
                        );
                    })}
                </div>
            )}

            {media.last_page > 1 && (
                <div className="mt-6 flex items-center justify-between text-xs text-slate-600">
                    <span>
                        Page {media.current_page} of {media.last_page}
                    </span>
                    <div className="flex gap-2">
                        {media.prev_page_url && (
                            <Link
                                href={media.prev_page_url}
                                className="rounded-md border border-slate-200 bg-white px-3 py-1"
                            >
                                Previous
                            </Link>
                        )}
                        {media.next_page_url && (
                            <Link
                                href={media.next_page_url}
                                className="rounded-md border border-slate-200 bg-white px-3 py-1"
                            >
                                Next
                            </Link>
                        )}
                    </div>
                </div>
            )}

            {selected && (
                <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/50 p-4">
                    <form onSubmit={handleUpdate} className="w-full max-w-md rounded-2xl bg-white p-6 shadow-xl">
                        <div className="mb-4 flex items-center justify-between">
                            <h3 className="text-sm font-semibold text-slate-900">Attachment Details</h3>
                            <button
                                type="button"
                                onClick={() => setSelected(null)}
                                className="rounded p-1 text-slate-400 hover:bg-slate-100"
                            >
                                <X className="h-4 w-4" />
                            </button>
                        </div>

                        <div className="space-y-3 text-xs">
                            <div>
                                <label className="mb-1 block font-semibold text-slate-700">Public URL</label>
                                <input
                                    type="text"
                                    readOnly
                                    value={metaStr(selected.meta, 'url')}
                                    className="w-full rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-2 font-mono text-[11px]"
                                />
                            </div>
                            <div>
                                <label className="mb-1 block font-semibold text-slate-700">Title</label>
                                <input
                                    type="text"
                                    value={editForm.data.title}
                                    onChange={(e) => editForm.setData('title', e.target.value)}
                                    className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                                />
                            </div>
                            <div>
                                <label className="mb-1 block font-semibold text-slate-700">Alt Text</label>
                                <input
                                    type="text"
                                    value={editForm.data.alt_text}
                                    onChange={(e) => editForm.setData('alt_text', e.target.value)}
                                    className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                                />
                            </div>
                            <div>
                                <label className="mb-1 block font-semibold text-slate-700">Caption</label>
                                <textarea
                                    rows={2}
                                    value={editForm.data.excerpt}
                                    onChange={(e) => editForm.setData('excerpt', e.target.value)}
                                    className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                                />
                            </div>
                            {Object.values(editForm.errors).map((message) => (
                                <p key={message} className="text-rose-600">
                                    {message}
                                </p>
                            ))}
                        </div>

                        <div className="mt-5 flex justify-end gap-2">
                            <button
                                type="button"
                                onClick={() => setSelected(null)}
                                className="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-700"
                            >
                                Cancel
                            </button>
                            <button
                                type="submit"
                                disabled={editForm.processing}
                                className="inline-flex items-center gap-1 rounded-lg bg-brand-600 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-brand-700"
                            >
                                <Check className="h-3.5 w-3.5" />
                                Save Metadata
                            </button>
                        </div>
                    </form>
                </div>
            )}
        </AdminLayout>
    );
}
