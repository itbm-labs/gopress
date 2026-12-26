import { Deferred, Link } from '@inertiajs/react';
import { FileText, Files, Image as ImageIcon, MessageSquare, PenSquare, Plug, Plus, Users } from 'lucide-react';
import AdminLayout from '@/layouts/AdminLayout';
import { htmlToText } from '@/text';
import type { Comment, Post, Site } from '@/types/cms';

interface DashboardStats {
    published_posts: number;
    draft_posts: number;
    pages: number;
    media: number;
    pending_comments: number;
    users: number;
    active_plugins: number;
}

interface DashboardProps {
    site: Site;
    stats?: DashboardStats;
    recentPosts?: Post[];
    recentComments?: Comment[];
}

function StatCard({
    label,
    value,
    icon: Icon,
    href,
    accent,
}: {
    label: string;
    value: number;
    icon: typeof FileText;
    href: string;
    accent: string;
}) {
    return (
        <Link
            href={href}
            className="group rounded-xl border border-slate-200 bg-white p-4 shadow-2xs transition hover:border-brand-300 hover:shadow-xs"
        >
            <div className="flex items-center justify-between">
                <span className="text-xs font-medium text-slate-500">{label}</span>
                <span className={`rounded-lg p-2 ${accent}`}>
                    <Icon className="h-4 w-4" />
                </span>
            </div>
            <div className="mt-3 text-2xl font-semibold tracking-tight text-slate-900">{value}</div>
        </Link>
    );
}

export default function Dashboard({ site, stats, recentPosts, recentComments }: DashboardProps) {
    return (
        <AdminLayout
            title="Dashboard"
            subtitle={`${site?.name || 'GoPress'} · Active theme: ${site?.active_theme || 'starter-folio'}`}
            actions={
                <>
                    <Link
                        href="/admin/posts/create?type=post"
                        className="inline-flex items-center gap-1.5 rounded-lg bg-brand-600 px-3.5 py-2 text-xs font-semibold text-white shadow-xs transition hover:bg-brand-700"
                    >
                        <Plus className="h-4 w-4" />
                        New Post
                    </Link>
                    <Link
                        href="/admin/posts/create?type=page"
                        className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3.5 py-2 text-xs font-semibold text-slate-700 transition hover:bg-slate-50"
                    >
                        <PenSquare className="h-3.5 w-3.5" />
                        New Page
                    </Link>
                </>
            }
        >
            <Deferred
                data="stats"
                fallback={
                    <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                        {[0, 1, 2, 3].map((idx) => (
                            <div
                                key={idx}
                                className="h-24 animate-pulse rounded-xl border border-slate-200 bg-white p-4"
                            >
                                <div className="h-3 w-24 rounded bg-slate-200" />
                                <div className="mt-4 h-7 w-14 rounded bg-slate-200" />
                            </div>
                        ))}
                    </div>
                }
            >
                {stats && (
                    <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                        <StatCard
                            label="Published Posts"
                            value={stats.published_posts}
                            icon={FileText}
                            href="/admin/posts?type=post&status=publish"
                            accent="bg-brand-50 text-brand-600"
                        />
                        <StatCard
                            label="Drafts & Pages"
                            value={stats.draft_posts + stats.pages}
                            icon={Files}
                            href="/admin/posts?type=page"
                            accent="bg-indigo-50 text-indigo-600"
                        />
                        <StatCard
                            label="Pending Comments"
                            value={stats.pending_comments}
                            icon={MessageSquare}
                            href="/admin/comments?status=pending"
                            accent="bg-amber-50 text-amber-600"
                        />
                        <StatCard
                            label="Media & Plugins"
                            value={stats.media + stats.active_plugins}
                            icon={ImageIcon}
                            href="/admin/media"
                            accent="bg-emerald-50 text-emerald-600"
                        />
                    </div>
                )}
            </Deferred>

            <div className="mt-6 grid gap-6 lg:grid-cols-2">
                <section className="rounded-xl border border-slate-200 bg-white shadow-2xs">
                    <div className="flex items-center justify-between border-b border-slate-100 px-5 py-3.5">
                        <h2 className="text-sm font-semibold text-slate-900">Recent Entries</h2>
                        <Link
                            href="/admin/posts?type=post"
                            className="text-xs font-medium text-brand-600 hover:text-brand-700"
                        >
                            View all
                        </Link>
                    </div>
                    <Deferred
                        data="recentPosts"
                        fallback={
                            <div className="space-y-3 p-5">
                                {[0, 1, 2].map((i) => (
                                    <div key={i} className="h-10 animate-pulse rounded bg-slate-100" />
                                ))}
                            </div>
                        }
                    >
                        <div className="divide-y divide-slate-100">
                            {recentPosts && recentPosts.length > 0 ? (
                                recentPosts.map((post) => (
                                    <div key={post.id} className="flex items-center justify-between gap-3 px-5 py-3">
                                        <div className="min-w-0">
                                            <Link
                                                href={`/admin/posts/${post.id}/edit`}
                                                className="block truncate text-sm font-medium text-slate-900 hover:text-brand-600"
                                            >
                                                {post.title}
                                            </Link>
                                            <div className="mt-0.5 flex items-center gap-2 text-xs text-slate-500">
                                                <span className="capitalize">{post.post_type}</span>
                                                <span>·</span>
                                                <span>{post.author?.name || 'Author'}</span>
                                            </div>
                                        </div>
                                        <span className="shrink-0 rounded-full bg-slate-100 px-2.5 py-0.5 font-mono text-[11px] font-medium text-slate-700">
                                            {post.status}
                                        </span>
                                    </div>
                                ))
                            ) : (
                                <p className="p-5 text-sm text-slate-500">No entries yet.</p>
                            )}
                        </div>
                    </Deferred>
                </section>

                <section className="rounded-xl border border-slate-200 bg-white shadow-2xs">
                    <div className="flex items-center justify-between border-b border-slate-100 px-5 py-3.5">
                        <h2 className="text-sm font-semibold text-slate-900">Recent Comments</h2>
                        <Link
                            href="/admin/comments"
                            className="text-xs font-medium text-brand-600 hover:text-brand-700"
                        >
                            Moderate
                        </Link>
                    </div>
                    <Deferred
                        data="recentComments"
                        fallback={
                            <div className="space-y-3 p-5">
                                {[0, 1, 2].map((i) => (
                                    <div key={i} className="h-10 animate-pulse rounded bg-slate-100" />
                                ))}
                            </div>
                        }
                    >
                        <div className="divide-y divide-slate-100">
                            {recentComments && recentComments.length > 0 ? (
                                recentComments.map((comment) => (
                                    <div key={comment.id} className="px-5 py-3">
                                        <div className="flex items-center justify-between gap-2">
                                            <span className="text-xs font-semibold text-slate-900">
                                                {comment.author_name}
                                            </span>
                                            <span className="rounded-full bg-slate-100 px-2 py-0.5 font-mono text-[10px] text-slate-600">
                                                {comment.status}
                                            </span>
                                        </div>
                                        <p className="mt-1 line-clamp-2 text-xs text-slate-600">
                                            {htmlToText(comment.content)}
                                        </p>
                                        {comment.post && (
                                            <div className="mt-1 text-[11px] text-slate-400">
                                                on {comment.post.title}
                                            </div>
                                        )}
                                    </div>
                                ))
                            ) : (
                                <p className="p-5 text-sm text-slate-500">No comments yet.</p>
                            )}
                        </div>
                    </Deferred>
                </section>
            </div>

            {stats && (
                <div className="mt-6 grid gap-4 sm:grid-cols-3">
                    <Link
                        href="/admin/plugins"
                        className="flex items-center gap-3 rounded-xl border border-slate-200 bg-white p-4 text-sm transition hover:border-brand-300"
                    >
                        <Plug className="h-5 w-5 text-brand-600" />
                        <div>
                            <div className="font-semibold text-slate-900">
                                {stats.active_plugins} Running gRPC Plugins
                            </div>
                            <div className="text-xs text-slate-500">Crash-isolated subprocesses via go-plugin</div>
                        </div>
                    </Link>
                    <Link
                        href="/admin/users"
                        className="flex items-center gap-3 rounded-xl border border-slate-200 bg-white p-4 text-sm transition hover:border-brand-300"
                    >
                        <Users className="h-5 w-5 text-brand-600" />
                        <div>
                            <div className="font-semibold text-slate-900">{stats.users} Registered Users</div>
                            <div className="text-xs text-slate-500">WordPress RBAC roles & Application Passwords</div>
                        </div>
                    </Link>
                    <Link
                        href="/admin/health"
                        className="flex items-center gap-3 rounded-xl border border-slate-200 bg-white p-4 text-sm transition hover:border-brand-300"
                    >
                        <FileText className="h-5 w-5 text-brand-600" />
                        <div>
                            <div className="font-semibold text-slate-900">Site Health & Telemetry</div>
                            <div className="text-xs text-slate-500">Inspect DB, cache, queue, and RPC latency</div>
                        </div>
                    </Link>
                </div>
            )}
        </AdminLayout>
    );
}
