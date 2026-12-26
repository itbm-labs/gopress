import { Link, router, usePage } from '@inertiajs/react';
import {
    Activity,
    ExternalLink,
    FileText,
    Files,
    Globe,
    Image as ImageIcon,
    LayoutDashboard,
    LogOut,
    Menu as MenuIcon,
    MessageSquare,
    Palette,
    Plug,
    Settings,
    Tags,
    Users,
    X,
} from 'lucide-react';
import { type ReactNode, useMemo, useState } from 'react';
import type { SharedProps } from '@/types/cms';

interface AdminLayoutProps {
    title: string;
    subtitle?: string;
    actions?: ReactNode;
    children: ReactNode;
    fullBleed?: boolean;
}

interface NavItem {
    label: string;
    href: string;
    icon: typeof LayoutDashboard;
    matchPrefix?: string;
    exact?: boolean;
    capability?: string;
}

export default function AdminLayout({ title, subtitle, actions, children, fullBleed = false }: AdminLayoutProps) {
    const page = usePage<SharedProps>();
    const { auth, site } = page.props;
    const flash = page.flash as Record<string, unknown> | undefined;
    const errors = [...new Set(Object.values(page.props.errors ?? {}))];
    const toast = typeof flash?.toast === 'string' ? flash.toast : null;

    // Remember the dismissed response, not its text, so that the same message can come again.
    const [dismissedFlash, setDismissedFlash] = useState<object | null>(null);
    const [mobileOpen, setMobileOpen] = useState(false);

    const caps = useMemo(() => new Set(auth?.capabilities ?? []), [auth?.capabilities]);
    const can = (cap?: string) => !cap || caps.has(cap);

    const navGroups: Array<{ heading: string; items: NavItem[] }> = [
        {
            heading: 'Publishing',
            items: [
                { label: 'Dashboard', href: '/admin', icon: LayoutDashboard, exact: true },
                {
                    label: 'Posts',
                    href: '/admin/posts?type=post',
                    icon: FileText,
                    matchPrefix: '/admin/posts',
                    capability: 'edit_posts',
                },
                {
                    label: 'Pages',
                    href: '/admin/posts?type=page',
                    icon: Files,
                    capability: 'edit_pages',
                },
                {
                    label: 'Media Library',
                    href: '/admin/media',
                    icon: ImageIcon,
                    matchPrefix: '/admin/media',
                    capability: 'upload_files',
                },
                {
                    label: 'Taxonomies',
                    href: '/admin/taxonomies',
                    icon: Tags,
                    matchPrefix: '/admin/taxonomies',
                    capability: 'manage_categories',
                },
                {
                    label: 'Comments',
                    href: '/admin/comments',
                    icon: MessageSquare,
                    matchPrefix: '/admin/comments',
                    capability: 'moderate_comments',
                },
            ],
        },
        {
            heading: 'Appearance & Extensions',
            items: [
                {
                    label: 'Menus',
                    href: '/admin/menus',
                    icon: MenuIcon,
                    matchPrefix: '/admin/menus',
                    capability: 'edit_theme_options',
                },
                {
                    label: 'Themes',
                    href: '/admin/themes',
                    icon: Palette,
                    matchPrefix: '/admin/themes',
                    capability: 'switch_themes',
                },
                {
                    label: 'Plugins (gRPC)',
                    href: '/admin/plugins',
                    icon: Plug,
                    matchPrefix: '/admin/plugins',
                    capability: 'activate_plugins',
                },
            ],
        },
        {
            heading: 'System',
            items: [
                {
                    label: can('edit_users') ? 'Users & Tokens' : 'API Tokens',
                    href: '/admin/users',
                    icon: Users,
                    matchPrefix: '/admin/users',
                },
                {
                    label: 'Settings',
                    href: '/admin/settings',
                    icon: Settings,
                    matchPrefix: '/admin/settings',
                    capability: 'manage_options',
                },
                {
                    label: 'Site Health',
                    href: '/admin/health',
                    icon: Activity,
                    matchPrefix: '/admin/health',
                    capability: 'manage_options',
                },
                {
                    label: 'Network Admin',
                    href: '/network/admin',
                    icon: Globe,
                    matchPrefix: '/network/admin',
                    capability: 'manage_network',
                },
            ],
        },
    ];

    const isActive = (item: NavItem) => {
        const url = page.url;
        if (item.exact) {
            return url === item.href || url === '/admin/';
        }
        if (item.href.includes('type=page')) {
            return url.includes('/admin/posts') && url.includes('type=page');
        }
        if (item.href.includes('type=post')) {
            return url.includes('/admin/posts') && !url.includes('type=page');
        }
        return item.matchPrefix ? url.startsWith(item.matchPrefix) : url === item.href;
    };

    const handleLogout = () => {
        router.post('/logout');
    };

    const sidebarContent = (
        <div className="flex h-full flex-col bg-slate-950 text-slate-200">
            <div className="flex items-center justify-between border-b border-slate-800/80 px-4 py-4">
                <Link href="/admin" className="flex items-center gap-2.5">
                    <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-brand-500 font-mono text-sm font-bold text-white shadow-sm">
                        GP
                    </span>
                    <div className="min-w-0">
                        <div className="truncate text-sm font-semibold tracking-tight text-white">
                            {site?.name || 'GoPress'}
                        </div>
                        <div className="truncate font-mono text-[11px] text-slate-400">
                            {site?.domain || 'localhost'}
                        </div>
                    </div>
                </Link>
                <button
                    type="button"
                    onClick={() => setMobileOpen(false)}
                    className="rounded-md p-1 text-slate-400 hover:bg-slate-800 hover:text-white lg:hidden"
                    aria-label="Close sidebar"
                >
                    <X className="h-4 w-4" />
                </button>
            </div>

            <nav className="flex-1 space-y-5 overflow-y-auto px-3 py-4">
                {navGroups.map((group) => {
                    const visible = group.items.filter((i) => can(i.capability));
                    if (visible.length === 0) return null;
                    return (
                        <div key={group.heading}>
                            <div className="mb-1.5 px-2.5 text-[11px] font-semibold tracking-wider text-slate-500 uppercase">
                                {group.heading}
                            </div>
                            <ul className="space-y-0.5">
                                {visible.map((item) => {
                                    const Icon = item.icon;
                                    const active = isActive(item);
                                    return (
                                        <li key={item.label}>
                                            <Link
                                                href={item.href}
                                                onClick={() => setMobileOpen(false)}
                                                className={`flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-sm font-medium transition ${
                                                    active
                                                        ? 'bg-brand-600 text-white shadow-xs'
                                                        : 'text-slate-300 hover:bg-slate-900 hover:text-white'
                                                }`}
                                            >
                                                <Icon className="h-4 w-4 shrink-0" />
                                                <span className="truncate">{item.label}</span>
                                            </Link>
                                        </li>
                                    );
                                })}
                            </ul>
                        </div>
                    );
                })}
            </nav>

            <div className="border-t border-slate-800/80 p-3">
                <a
                    href="/"
                    target="_blank"
                    rel="noreferrer"
                    className="mb-2 flex items-center justify-between rounded-lg border border-slate-800 bg-slate-900/70 px-3 py-2 text-xs font-medium text-slate-300 transition hover:border-slate-700 hover:text-white"
                >
                    <span>View Live Site</span>
                    <ExternalLink className="h-3.5 w-3.5" />
                </a>
                {auth?.user && (
                    <div className="flex items-center justify-between gap-2 rounded-lg px-2 py-1.5">
                        <div className="min-w-0">
                            <div className="truncate text-xs font-semibold text-white">{auth.user.name}</div>
                            <div className="truncate font-mono text-[11px] text-slate-400">{auth.user.role}</div>
                        </div>
                        <button
                            type="button"
                            onClick={handleLogout}
                            className="rounded-md p-1.5 text-slate-400 transition hover:bg-slate-800 hover:text-white"
                            title="Sign out"
                        >
                            <LogOut className="h-4 w-4" />
                        </button>
                    </div>
                )}
            </div>
        </div>
    );

    return (
        <div className="flex min-h-screen bg-slate-50 text-slate-900">
            <aside className="hidden w-60 shrink-0 lg:block">
                <div className="sticky top-0 h-screen">{sidebarContent}</div>
            </aside>

            {mobileOpen && (
                <div className="fixed inset-0 z-50 flex lg:hidden">
                    <div
                        className="fixed inset-0 bg-slate-950/50 backdrop-blur-xs"
                        onClick={() => setMobileOpen(false)}
                    />
                    <div className="relative z-10 w-64 max-w-[80vw]">{sidebarContent}</div>
                </div>
            )}

            <div className="flex min-w-0 flex-1 flex-col">
                <header className="sticky top-0 z-20 flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 bg-white/95 px-4 py-3 backdrop-blur-xs sm:px-6">
                    <div className="flex items-center gap-3">
                        <button
                            type="button"
                            onClick={() => setMobileOpen(true)}
                            className="rounded-lg border border-slate-200 p-1.5 text-slate-600 hover:bg-slate-100 lg:hidden"
                            aria-label="Open navigation"
                        >
                            <MenuIcon className="h-4 w-4" />
                        </button>
                        <div>
                            <h1 className="text-lg font-semibold tracking-tight text-slate-900">{title}</h1>
                            {subtitle && <p className="text-xs text-slate-500">{subtitle}</p>}
                        </div>
                    </div>
                    {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
                </header>

                {toast && dismissedFlash !== flash && (
                    <div className="mx-4 mt-4 flex items-center justify-between rounded-lg border border-emerald-200 bg-emerald-50 px-4 py-2.5 text-sm text-emerald-900 sm:mx-6">
                        <span>{toast}</span>
                        <button
                            type="button"
                            onClick={() => setDismissedFlash(flash ?? null)}
                            className="ml-4 rounded p-0.5 text-emerald-700 hover:bg-emerald-100"
                            aria-label="Dismiss notification"
                        >
                            <X className="h-4 w-4" />
                        </button>
                    </div>
                )}

                {errors.length > 0 && (
                    <ul
                        role="alert"
                        className="mx-4 mt-4 space-y-1 rounded-lg border border-rose-200 bg-rose-50 px-4 py-2.5 text-sm text-rose-900 sm:mx-6"
                    >
                        {errors.map((message) => (
                            <li key={message}>{message}</li>
                        ))}
                    </ul>
                )}

                <main className={fullBleed ? 'flex-1' : 'mx-auto w-full max-w-7xl flex-1 p-4 sm:p-6'}>{children}</main>
            </div>
        </div>
    );
}
