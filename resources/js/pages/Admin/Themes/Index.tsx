import { router, useForm } from '@inertiajs/react';
import { Check, Palette, Save } from 'lucide-react';
import type { FormEvent } from 'react';
import AdminLayout from '@/layouts/AdminLayout';
import type { ThemeJSON } from '@/types/cms';

interface ThemesIndexProps {
    themes: ThemeJSON[];
    activeTheme: string;
    overrides?: Record<string, string>;
    customCSS?: string;
}

export default function ThemesIndex({ themes, activeTheme, overrides, customCSS }: ThemesIndexProps) {
    const active = themes.find((t) => t.slug === activeTheme);
    const defaultColors = active?.settings?.colors ?? {};

    const customizer = useForm({
        overrides: { ...overrides },
        custom_css: customCSS ?? '',
    });

    const activate = (slug: string) => {
        router.post('/admin/themes/activate', { slug });
    };

    const saveCustomizer = (e: FormEvent) => {
        e.preventDefault();
        customizer.post('/admin/themes/customize');
    };

    return (
        <AdminLayout
            title="Themes"
            subtitle="WordPress Template Hierarchy with child-theme inheritance and theme.json design tokens"
        >
            <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
                {themes.map((theme) => {
                    const isActive = theme.slug === activeTheme;
                    const colors = Object.entries(theme.settings?.colors ?? {}).slice(0, 6);
                    return (
                        <div
                            key={theme.slug}
                            className={`flex flex-col justify-between rounded-xl border bg-white p-5 shadow-2xs transition ${
                                isActive ? 'border-brand-500 ring-2 ring-brand-500/15' : 'border-slate-200'
                            }`}
                        >
                            <div>
                                <div className="flex items-start justify-between gap-2">
                                    <div>
                                        <h2 className="text-base font-semibold text-slate-900">{theme.name}</h2>
                                        <div className="mt-0.5 flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-slate-400">
                                            <span>{theme.slug}</span>
                                            <span>v{theme.version}</span>
                                            {theme.parent && (
                                                <span className="rounded bg-indigo-50 px-1.5 py-0.5 text-indigo-700">
                                                    child of {theme.parent}
                                                </span>
                                            )}
                                        </div>
                                    </div>
                                    {isActive && (
                                        <span className="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2.5 py-0.5 text-[11px] font-semibold text-emerald-700">
                                            <Check className="h-3 w-3" />
                                            Active
                                        </span>
                                    )}
                                </div>
                                {theme.description && (
                                    <p className="mt-3 text-xs leading-relaxed text-slate-600">{theme.description}</p>
                                )}

                                {colors.length > 0 && (
                                    <div className="mt-4 flex flex-wrap gap-1.5">
                                        {colors.map(([token, hex]) => (
                                            <span
                                                key={token}
                                                className="inline-flex items-center gap-1.5 rounded-md border border-slate-200 px-2 py-0.5 text-[10px] text-slate-600"
                                            >
                                                <span
                                                    className="h-2.5 w-2.5 rounded-full border border-slate-300"
                                                    style={{ backgroundColor: hex }}
                                                />
                                                {token}
                                            </span>
                                        ))}
                                    </div>
                                )}
                            </div>

                            <div className="mt-5 border-t border-slate-100 pt-3.5">
                                {isActive ? (
                                    <a
                                        href="/"
                                        target="_blank"
                                        rel="noreferrer"
                                        className="block w-full rounded-lg border border-slate-200 py-1.5 text-center text-xs font-semibold text-slate-700 hover:bg-slate-50"
                                    >
                                        Preview Live Theme
                                    </a>
                                ) : (
                                    <button
                                        type="button"
                                        onClick={() => activate(theme.slug)}
                                        className="w-full rounded-lg bg-slate-900 py-1.5 text-xs font-semibold text-white transition hover:bg-slate-800"
                                    >
                                        Activate Theme
                                    </button>
                                )}
                            </div>
                        </div>
                    );
                })}
            </div>

            {/* Theme Customizer */}
            <form onSubmit={saveCustomizer} className="mt-8 rounded-xl border border-slate-200 bg-white p-6 shadow-2xs">
                <div className="mb-4 flex items-center gap-2">
                    <Palette className="h-4 w-4 text-brand-600" />
                    <h2 className="text-sm font-semibold text-slate-900">Theme Customizer & Additional CSS</h2>
                </div>

                {Object.keys(defaultColors).length > 0 && (
                    <div className="mb-5 grid gap-3 sm:grid-cols-2 md:grid-cols-3">
                        {Object.entries(defaultColors).map(([key, fallback]) => {
                            const cssKey = `color-${key}`;
                            const val = customizer.data.overrides[cssKey] ?? fallback;
                            return (
                                <div
                                    key={key}
                                    className="flex items-center justify-between rounded-lg border border-slate-200 px-3 py-2 text-xs"
                                >
                                    <div>
                                        <div className="font-semibold text-slate-800">{key}</div>
                                        <div className="font-mono text-[10px] text-slate-400">--gp-{cssKey}</div>
                                    </div>
                                    <input
                                        type="color"
                                        value={val.startsWith('#') ? val : '#1d6ce0'}
                                        onChange={(e) =>
                                            customizer.setData('overrides', {
                                                ...customizer.data.overrides,
                                                [cssKey]: e.target.value,
                                            })
                                        }
                                        className="h-7 w-10 cursor-pointer rounded border border-slate-200"
                                    />
                                </div>
                            );
                        })}
                    </div>
                )}

                <div>
                    <label className="mb-1.5 block text-xs font-semibold text-slate-700">Additional Custom CSS</label>
                    <textarea
                        rows={6}
                        value={customizer.data.custom_css}
                        onChange={(e) => customizer.setData('custom_css', e.target.value)}
                        placeholder="/* Custom site-wide CSS rules injected after theme.json variables */"
                        className="w-full rounded-lg border border-slate-200 bg-slate-50 p-3 font-mono text-xs outline-none focus:border-brand-500"
                    />
                </div>

                <div className="mt-4 flex justify-end">
                    <button
                        type="submit"
                        disabled={customizer.processing}
                        className="inline-flex items-center gap-1.5 rounded-lg bg-brand-600 px-4 py-2 text-xs font-semibold text-white hover:bg-brand-700"
                    >
                        <Save className="h-3.5 w-3.5" />
                        Save Customizations
                    </button>
                </div>
            </form>
        </AdminLayout>
    );
}
