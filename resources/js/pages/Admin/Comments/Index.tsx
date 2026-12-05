import { Link, router } from '@inertiajs/react';
import { Check, Clock, ShieldAlert, Trash2 } from 'lucide-react';
import AdminLayout from '@/layouts/AdminLayout';
import type { Comment, Paginator } from '@/types/cms';

interface CommentsIndexProps {
    comments: Paginator<Comment>;
    filters: { status?: string };
}

const TABS = [
    { value: 'all', label: 'All' },
    { value: 'pending', label: 'Pending' },
    { value: 'approved', label: 'Approved' },
    { value: 'spam', label: 'Spam' },
    { value: 'trash', label: 'Trash' },
];

export default function CommentsIndex({ comments, filters }: CommentsIndexProps) {
    const activeStatus = filters?.status || 'all';

    const setStatus = (commentId: number, status: string) => {
        router.patch(`/admin/comments/${commentId}`, { status }, { preserveScroll: true });
    };

    const deleteComment = (commentId: number) => {
        if (!window.confirm('Delete this comment permanently?')) return;
        router.delete(`/admin/comments/${commentId}`, { preserveScroll: true });
    };

    return (
        <AdminLayout title="Comments" subtitle={`${comments.total} comments in moderation queue`}>
            <div className="rounded-xl border border-slate-200 bg-white shadow-2xs">
                <div className="flex flex-wrap items-center gap-1 border-b border-slate-100 px-4 py-3">
                    {TABS.map((tab) => (
                        <button
                            key={tab.value}
                            type="button"
                            onClick={() =>
                                router.get(
                                    '/admin/comments',
                                    { status: tab.value },
                                    { preserveState: true, replace: true },
                                )
                            }
                            className={`rounded-md px-3 py-1 text-xs font-medium transition ${
                                activeStatus === tab.value
                                    ? 'bg-brand-50 text-brand-700'
                                    : 'text-slate-600 hover:bg-slate-100'
                            }`}
                        >
                            {tab.label}
                        </button>
                    ))}
                </div>

                <div className="divide-y divide-slate-100">
                    {comments.data.length === 0 ? (
                        <p className="px-5 py-10 text-center text-sm text-slate-500">
                            No comments found for this status.
                        </p>
                    ) : (
                        comments.data.map((comment) => (
                            <div
                                key={comment.id}
                                className="flex flex-wrap items-start justify-between gap-4 px-5 py-4"
                            >
                                <div className="min-w-0 flex-1">
                                    <div className="flex flex-wrap items-center gap-2">
                                        <span className="text-sm font-semibold text-slate-900">
                                            {comment.author_name}
                                        </span>
                                        <span className="font-mono text-[11px] text-slate-400">
                                            {comment.author_email}
                                        </span>
                                        <span className="rounded-full bg-slate-100 px-2 py-0.5 font-mono text-[10px] font-medium text-slate-700">
                                            {comment.status}
                                        </span>
                                    </div>
                                    <p className="mt-1.5 text-sm text-slate-700">
                                        {comment.content.replace(/<[^>]+>/g, '')}
                                    </p>
                                    <div className="mt-1.5 text-[11px] text-slate-400">
                                        {comment.post && (
                                            <Link
                                                href={`/admin/posts/${comment.post.id}/edit`}
                                                className="font-medium text-brand-600 hover:underline"
                                            >
                                                {comment.post.title}
                                            </Link>
                                        )}
                                        {' · '}
                                        {new Date(comment.created_at).toLocaleString()}
                                    </div>
                                </div>

                                <div className="flex shrink-0 items-center gap-1.5 text-xs">
                                    {comment.status !== 'approved' && (
                                        <button
                                            type="button"
                                            onClick={() => setStatus(comment.id, 'approved')}
                                            className="inline-flex items-center gap-1 rounded-md border border-emerald-200 bg-emerald-50 px-2.5 py-1 font-medium text-emerald-700 hover:bg-emerald-100"
                                        >
                                            <Check className="h-3.5 w-3.5" />
                                            Approve
                                        </button>
                                    )}
                                    {comment.status !== 'pending' && (
                                        <button
                                            type="button"
                                            onClick={() => setStatus(comment.id, 'pending')}
                                            className="inline-flex items-center gap-1 rounded-md border border-slate-200 px-2.5 py-1 text-slate-600 hover:bg-slate-50"
                                        >
                                            <Clock className="h-3.5 w-3.5" />
                                            Hold
                                        </button>
                                    )}
                                    {comment.status !== 'spam' && (
                                        <button
                                            type="button"
                                            onClick={() => setStatus(comment.id, 'spam')}
                                            className="inline-flex items-center gap-1 rounded-md border border-amber-200 bg-amber-50 px-2.5 py-1 text-amber-700 hover:bg-amber-100"
                                        >
                                            <ShieldAlert className="h-3.5 w-3.5" />
                                            Spam
                                        </button>
                                    )}
                                    <button
                                        type="button"
                                        onClick={() => deleteComment(comment.id)}
                                        className="rounded-md p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                                        title="Delete permanently"
                                    >
                                        <Trash2 className="h-4 w-4" />
                                    </button>
                                </div>
                            </div>
                        ))
                    )}
                </div>

                {comments.last_page > 1 && (
                    <div className="flex items-center justify-between border-t border-slate-100 px-4 py-3 text-xs text-slate-600">
                        <span>
                            Page {comments.current_page} of {comments.last_page}
                        </span>
                        <div className="flex gap-2">
                            {comments.prev_page_url && (
                                <Link
                                    href={comments.prev_page_url}
                                    className="rounded border border-slate-200 px-3 py-1"
                                >
                                    Previous
                                </Link>
                            )}
                            {comments.next_page_url && (
                                <Link
                                    href={comments.next_page_url}
                                    className="rounded border border-slate-200 px-3 py-1"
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
