import { router, useForm } from '@inertiajs/react';
import { ArrowDown, ArrowUp, Plus, Save, Trash2 } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import AdminLayout from '@/layouts/AdminLayout';
import type { Menu, MenuItem, Post } from '@/types/cms';

interface MenusIndexProps {
    menus: Menu[];
    pages: Post[];
    locations: string[];
}

/** Returns the menus of the page that the server sent back. */
function menusOf(page: { props: object }): Menu[] {
    return (page.props as MenusIndexProps).menus;
}

export default function MenusIndex({ menus, pages, locations }: MenusIndexProps) {
    const [selectedId, setSelectedId] = useState<number | 'new'>(menus[0]?.id ?? 'new');
    const activeMenu = menus.find((m) => m.id === selectedId);

    const form = useForm<{ name: string; location: string; items: MenuItem[] }>({
        name: activeMenu?.name ?? '',
        location: activeMenu?.location ?? 'primary',
        items: activeMenu?.items ?? [],
    });

    const [customLabel, setCustomLabel] = useState('');
    const [customURL, setCustomURL] = useState('');

    const selectMenu = (id: number | 'new', list = menus) => {
        setSelectedId(id);
        const found = list.find((m) => m.id === id);
        form.clearErrors();
        form.setData({
            name: found?.name ?? '',
            location: found?.location ?? 'primary',
            items: found?.items ?? [],
        });
    };

    const addCustomLink = (e: FormEvent) => {
        e.preventDefault();
        if (!customLabel.trim() || !customURL.trim()) return;
        form.setData('items', [
            ...form.data.items,
            {
                id: `item_${Date.now()}`,
                label: customLabel.trim(),
                url: customURL.trim(),
                type: 'custom',
            },
        ]);
        setCustomLabel('');
        setCustomURL('');
    };

    const addPageLink = (page: Post) => {
        form.setData('items', [
            ...form.data.items,
            {
                id: `page_${page.id}_${Date.now()}`,
                label: page.title,
                url: `/${page.slug}/`,
                type: 'page',
                object_id: page.id,
            },
        ]);
    };

    const moveItem = (idx: number, delta: -1 | 1) => {
        const list = [...form.data.items];
        const target = idx + delta;
        if (target < 0 || target >= list.length) return;
        const [item] = list.splice(idx, 1);
        list.splice(target, 0, item);
        form.setData('items', list);
    };

    const removeItem = (id: string) => {
        form.setData(
            'items',
            form.data.items.filter((i) => i.id !== id),
        );
    };

    const handleSave = (e: FormEvent) => {
        e.preventDefault();
        if (selectedId === 'new') {
            form.post('/admin/menus', {
                onSuccess: (page) => {
                    const updated = menusOf(page);
                    const created = updated.find((m) => !menus.some((old) => old.id === m.id));
                    if (created) selectMenu(created.id, updated);
                },
            });
        } else {
            form.put(`/admin/menus/${selectedId}`);
        }
    };

    const handleDeleteMenu = () => {
        if (selectedId === 'new') return;
        if (!window.confirm('Delete this navigation menu?')) return;
        router.delete(`/admin/menus/${selectedId}`, {
            onSuccess: (page) => {
                const updated = menusOf(page);
                selectMenu(updated[0]?.id ?? 'new', updated);
            },
        });
    };

    return (
        <AdminLayout
            title="Navigation Menus"
            subtitle="Configure theme navigation locations such as primary, footer, and mobile"
            actions={
                <button
                    type="button"
                    onClick={() => selectMenu('new')}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 hover:bg-slate-50"
                >
                    <Plus className="h-3.5 w-3.5" />
                    New Menu
                </button>
            }
        >
            <div className="mb-5 flex flex-wrap gap-2">
                {menus.map((m) => (
                    <button
                        key={m.id}
                        type="button"
                        onClick={() => selectMenu(m.id)}
                        className={`rounded-lg px-3 py-1.5 text-xs font-semibold transition ${
                            selectedId === m.id
                                ? 'bg-slate-900 text-white'
                                : 'border border-slate-200 bg-white text-slate-700 hover:bg-slate-100'
                        }`}
                    >
                        {m.name} {m.location ? `(${m.location})` : ''}
                    </button>
                ))}
            </div>

            <div className="grid gap-6 lg:grid-cols-[320px_1fr]">
                <div className="space-y-4">
                    <form
                        onSubmit={addCustomLink}
                        className="rounded-xl border border-slate-200 bg-white p-4 shadow-2xs"
                    >
                        <h3 className="mb-3 text-xs font-semibold tracking-wider text-slate-500 uppercase">
                            Add Custom Link
                        </h3>
                        <div className="space-y-2.5 text-xs">
                            <input
                                type="text"
                                value={customLabel}
                                onChange={(e) => setCustomLabel(e.target.value)}
                                placeholder="Link Label"
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                            />
                            <input
                                type="text"
                                value={customURL}
                                onChange={(e) => setCustomURL(e.target.value)}
                                placeholder="/about or https://..."
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono"
                            />
                            <button
                                type="submit"
                                className="inline-flex w-full items-center justify-center gap-1 rounded-lg border border-slate-200 bg-slate-50 py-1.5 font-semibold text-slate-700 hover:bg-slate-100"
                            >
                                <Plus className="h-3.5 w-3.5" />
                                Add to Menu
                            </button>
                        </div>
                    </form>

                    <div className="rounded-xl border border-slate-200 bg-white p-4 shadow-2xs">
                        <h3 className="mb-3 text-xs font-semibold tracking-wider text-slate-500 uppercase">
                            Published Pages
                        </h3>
                        <div className="space-y-1.5">
                            {pages.length === 0 ? (
                                <p className="text-xs text-slate-400">No published pages.</p>
                            ) : (
                                pages.map((page) => (
                                    <div key={page.id} className="flex items-center justify-between gap-2 text-xs">
                                        <span className="truncate text-slate-700">{page.title}</span>
                                        <button
                                            type="button"
                                            onClick={() => addPageLink(page)}
                                            className="rounded border border-slate-200 px-2 py-0.5 text-[11px] font-medium text-brand-600 hover:bg-brand-50"
                                        >
                                            Add
                                        </button>
                                    </div>
                                ))
                            )}
                        </div>
                    </div>
                </div>

                <form onSubmit={handleSave} className="rounded-xl border border-slate-200 bg-white p-5 shadow-2xs">
                    <div className="mb-5 grid gap-3 sm:grid-cols-2">
                        <div>
                            <label className="mb-1 block text-xs font-semibold text-slate-700">Menu Name</label>
                            <input
                                type="text"
                                required
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                placeholder="Primary Header"
                                className="w-full rounded-lg border border-slate-200 px-3 py-2 text-xs"
                            />
                            {form.errors.name && <p className="mt-1 text-xs text-rose-600">{form.errors.name}</p>}
                        </div>
                        <div>
                            <label className="mb-1 block text-xs font-semibold text-slate-700">Theme Location</label>
                            <select
                                value={form.data.location}
                                onChange={(e) => form.setData('location', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-3 py-2 text-xs"
                            >
                                <option value="">Unassigned</option>
                                {locations.map((loc) => (
                                    <option key={loc} value={loc}>
                                        {loc}
                                    </option>
                                ))}
                            </select>
                        </div>
                    </div>

                    <div className="space-y-2">
                        {form.data.items.length === 0 ? (
                            <p className="rounded-lg border border-dashed border-slate-200 py-8 text-center text-xs text-slate-500">
                                Add links from the left panel to build your navigation structure.
                            </p>
                        ) : (
                            form.data.items.map((item, idx) => (
                                <div
                                    key={item.id}
                                    className="flex items-center justify-between gap-3 rounded-lg border border-slate-200 bg-slate-50/70 px-3 py-2.5"
                                >
                                    <div className="min-w-0">
                                        <div className="text-xs font-semibold text-slate-900">{item.label}</div>
                                        <div className="truncate font-mono text-[11px] text-slate-500">{item.url}</div>
                                    </div>
                                    <div className="flex items-center gap-1">
                                        <button
                                            type="button"
                                            disabled={idx === 0}
                                            onClick={() => moveItem(idx, -1)}
                                            className="rounded p-1 text-slate-500 hover:bg-slate-200 disabled:opacity-30"
                                        >
                                            <ArrowUp className="h-3.5 w-3.5" />
                                        </button>
                                        <button
                                            type="button"
                                            disabled={idx === form.data.items.length - 1}
                                            onClick={() => moveItem(idx, 1)}
                                            className="rounded p-1 text-slate-500 hover:bg-slate-200 disabled:opacity-30"
                                        >
                                            <ArrowDown className="h-3.5 w-3.5" />
                                        </button>
                                        <button
                                            type="button"
                                            onClick={() => removeItem(item.id)}
                                            className="rounded p-1 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                                        >
                                            <Trash2 className="h-3.5 w-3.5" />
                                        </button>
                                    </div>
                                </div>
                            ))
                        )}
                    </div>

                    <div className="mt-6 flex items-center justify-between border-t border-slate-100 pt-4">
                        {selectedId !== 'new' ? (
                            <button
                                type="button"
                                onClick={handleDeleteMenu}
                                className="text-xs font-medium text-rose-600 hover:underline"
                            >
                                Delete Menu
                            </button>
                        ) : (
                            <span />
                        )}
                        <button
                            type="submit"
                            disabled={form.processing}
                            className="inline-flex items-center gap-1.5 rounded-lg bg-brand-600 px-4 py-2 text-xs font-semibold text-white hover:bg-brand-700"
                        >
                            <Save className="h-3.5 w-3.5" />
                            {selectedId === 'new' ? 'Create Menu' : 'Save Menu'}
                        </button>
                    </div>
                </form>
            </div>
        </AdminLayout>
    );
}
