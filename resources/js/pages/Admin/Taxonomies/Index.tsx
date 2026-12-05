import { router, useForm } from '@inertiajs/react';
import { Plus, Trash2 } from 'lucide-react';
import type { FormEvent } from 'react';
import AdminLayout from '@/layouts/AdminLayout';
import type { Taxonomy, Term } from '@/types/cms';

interface TaxonomiesIndexProps {
    taxonomies: Taxonomy[];
}

export default function TaxonomiesIndex({ taxonomies }: TaxonomiesIndexProps) {
    const form = useForm({
        taxonomy_id: taxonomies[0]?.id ?? 0,
        parent_id: null as number | null,
        name: '',
        slug: '',
        description: '',
    });

    const selectedTax = taxonomies.find((t) => t.id === form.data.taxonomy_id);

    const handleCreate = (e: FormEvent) => {
        e.preventDefault();
        form.post('/admin/taxonomies/terms', {
            onSuccess: () => form.reset('name', 'slug', 'description', 'parent_id'),
        });
    };

    const handleDelete = (term: Term) => {
        if (!window.confirm(`Delete term "${term.name}"?`)) return;
        router.delete(`/admin/taxonomies/terms/${term.id}`);
    };

    return (
        <AdminLayout
            title="Taxonomies"
            subtitle="Organize posts and custom post types with categories, tags, and plugin taxonomies"
        >
            <div className="grid gap-6 lg:grid-cols-[340px_1fr]">
                <form
                    onSubmit={handleCreate}
                    className="h-fit rounded-xl border border-slate-200 bg-white p-5 shadow-2xs"
                >
                    <h2 className="mb-4 text-sm font-semibold text-slate-900">Add New Term</h2>
                    <div className="space-y-3 text-xs">
                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Taxonomy</label>
                            <select
                                value={form.data.taxonomy_id}
                                onChange={(e) =>
                                    form.setData({
                                        ...form.data,
                                        taxonomy_id: Number(e.target.value),
                                        parent_id: null,
                                    })
                                }
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                            >
                                {taxonomies.map((tax) => (
                                    <option key={tax.id} value={tax.id}>
                                        {tax.label} ({tax.slug})
                                    </option>
                                ))}
                            </select>
                        </div>

                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Name</label>
                            <input
                                type="text"
                                required
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                placeholder="e.g. Engineering"
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                            />
                            {form.errors.name && <p className="mt-1 text-rose-600">{form.errors.name}</p>}
                        </div>

                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Slug (optional)</label>
                            <input
                                type="text"
                                value={form.data.slug}
                                onChange={(e) => form.setData('slug', e.target.value)}
                                placeholder="auto-generated"
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono"
                            />
                        </div>

                        {selectedTax?.hierarchical && (
                            <div>
                                <label className="mb-1 block font-semibold text-slate-700">Parent Term</label>
                                <select
                                    value={form.data.parent_id ?? ''}
                                    onChange={(e) =>
                                        form.setData('parent_id', e.target.value ? Number(e.target.value) : null)
                                    }
                                    className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                                >
                                    <option value="">None (top-level)</option>
                                    {(selectedTax.terms ?? []).map((t) => (
                                        <option key={t.id} value={t.id}>
                                            {t.name}
                                        </option>
                                    ))}
                                </select>
                            </div>
                        )}

                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Description</label>
                            <textarea
                                rows={3}
                                value={form.data.description}
                                onChange={(e) => form.setData('description', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                            />
                        </div>

                        <button
                            type="submit"
                            disabled={form.processing}
                            className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-brand-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-brand-700"
                        >
                            <Plus className="h-3.5 w-3.5" />
                            Create Term
                        </button>
                    </div>
                </form>

                <div className="space-y-6">
                    {taxonomies.map((tax) => (
                        <section key={tax.id} className="rounded-xl border border-slate-200 bg-white shadow-2xs">
                            <div className="flex items-center justify-between border-b border-slate-100 px-5 py-3.5">
                                <div>
                                    <h2 className="text-sm font-semibold text-slate-900">{tax.label}</h2>
                                    <p className="font-mono text-[11px] text-slate-400">
                                        slug: {tax.slug} · rewrite: /{tax.rewrite_slug || tax.slug}/
                                        {tax.hierarchical ? ' · hierarchical' : ' · flat'}
                                    </p>
                                </div>
                                <span className="rounded-full bg-slate-100 px-2.5 py-0.5 text-xs font-medium text-slate-600">
                                    {(tax.terms ?? []).length} terms
                                </span>
                            </div>

                            <div className="divide-y divide-slate-100">
                                {(tax.terms ?? []).length === 0 ? (
                                    <p className="px-5 py-6 text-xs text-slate-500">No terms created yet.</p>
                                ) : (
                                    (tax.terms ?? []).map((term) => (
                                        <div
                                            key={term.id}
                                            className="flex items-center justify-between gap-4 px-5 py-3"
                                        >
                                            <div>
                                                <div className="text-sm font-medium text-slate-900">{term.name}</div>
                                                <div className="font-mono text-[11px] text-slate-400">
                                                    /{term.slug}
                                                    {term.description ? ` · ${term.description}` : ''}
                                                </div>
                                            </div>
                                            <div className="flex items-center gap-3">
                                                <span className="rounded bg-slate-100 px-2 py-0.5 text-xs text-slate-600">
                                                    {term.count} items
                                                </span>
                                                <button
                                                    type="button"
                                                    onClick={() => handleDelete(term)}
                                                    className="rounded p-1 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                                                    title="Delete term"
                                                >
                                                    <Trash2 className="h-4 w-4" />
                                                </button>
                                            </div>
                                        </div>
                                    ))
                                )}
                            </div>
                        </section>
                    ))}
                </div>
            </div>
        </AdminLayout>
    );
}
