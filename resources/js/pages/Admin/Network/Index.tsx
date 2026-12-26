import { router, useForm } from '@inertiajs/react';
import { Globe, Plus } from 'lucide-react';
import type { FormEvent } from 'react';
import AdminLayout from '@/layouts/AdminLayout';
import { megabytes } from '@/text';
import type { Site } from '@/types/cms';

interface NetworkIndexProps {
    sites: Site[];
    storageBytes: Record<string, number>;
}

export default function NetworkIndex({ sites, storageBytes }: NetworkIndexProps) {
    const form = useForm({
        domain: '',
        path: '/',
        name: '',
        tagline: '',
        active_theme: 'starter-folio',
        storage_quota_mb: 1024,
    });

    const createSite = (e: FormEvent) => {
        e.preventDefault();
        form.post('/network/admin/sites', {
            onSuccess: () => form.reset('domain', 'name', 'tagline'),
        });
    };

    const toggleArchive = (site: Site) => {
        router.patch(`/network/admin/sites/${site.id}`, {
            is_archived: !site.is_archived,
        });
    };

    const updateQuota = (site: Site, input: HTMLInputElement) => {
        const quota = Number(input.value);
        if (quota === site.storage_quota_mb) return;
        router.patch(
            `/network/admin/sites/${site.id}`,
            { storage_quota_mb: quota },
            {
                preserveScroll: true,
                onError: () => {
                    input.value = String(site.storage_quota_mb);
                },
            },
        );
    };

    return (
        <AdminLayout
            title="Multisite Network Admin"
            subtitle="Super Admin tenant provisioning across custom domains and subdirectory paths"
        >
            <div className="grid gap-6 lg:grid-cols-[340px_1fr]">
                <form
                    onSubmit={createSite}
                    className="h-fit space-y-3 rounded-xl border border-slate-200 bg-white p-5 text-xs shadow-2xs"
                >
                    <div className="flex items-center gap-2 font-semibold text-slate-900">
                        <Globe className="h-4 w-4 text-brand-600" />
                        Provision New Site
                    </div>
                    <div>
                        <label className="mb-1 block font-semibold text-slate-700">Domain</label>
                        <input
                            type="text"
                            required
                            value={form.data.domain}
                            onChange={(e) => form.setData('domain', e.target.value)}
                            placeholder="docs.example.com"
                            className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono"
                        />
                    </div>
                    <div className="grid grid-cols-2 gap-2">
                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Path</label>
                            <input
                                type="text"
                                value={form.data.path}
                                onChange={(e) => form.setData('path', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono"
                            />
                        </div>
                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Quota (MB)</label>
                            <input
                                type="number"
                                min={1}
                                value={form.data.storage_quota_mb}
                                onChange={(e) => form.setData('storage_quota_mb', Number(e.target.value))}
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                            />
                        </div>
                    </div>
                    <div>
                        <label className="mb-1 block font-semibold text-slate-700">Site Name</label>
                        <input
                            type="text"
                            required
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                            placeholder="GoPress Docs"
                            className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                        />
                    </div>
                    <div>
                        <label className="mb-1 block font-semibold text-slate-700">Tagline</label>
                        <input
                            type="text"
                            value={form.data.tagline}
                            onChange={(e) => form.setData('tagline', e.target.value)}
                            className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                        />
                    </div>
                    <div>
                        <label className="mb-1 block font-semibold text-slate-700">Initial Theme Slug</label>
                        <input
                            type="text"
                            value={form.data.active_theme}
                            onChange={(e) => form.setData('active_theme', e.target.value)}
                            className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono"
                        />
                    </div>
                    <button
                        type="submit"
                        disabled={form.processing}
                        className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-brand-600 py-2 font-semibold text-white hover:bg-brand-700"
                    >
                        <Plus className="h-3.5 w-3.5" />
                        Provision Site
                    </button>
                </form>

                <section className="rounded-xl border border-slate-200 bg-white shadow-2xs">
                    <div className="border-b border-slate-100 px-5 py-3.5 text-sm font-semibold text-slate-900">
                        Network Sites ({sites.length})
                    </div>
                    <div className="divide-y divide-slate-100 text-xs">
                        {sites.map((s) => (
                            <div key={s.id} className="flex flex-wrap items-center justify-between gap-4 px-5 py-4">
                                <div>
                                    <div className="flex items-center gap-2">
                                        <span className="text-sm font-semibold text-slate-900">{s.name}</span>
                                        {s.is_primary && (
                                            <span className="rounded-full bg-brand-50 px-2 py-0.5 font-mono text-[10px] font-semibold text-brand-700">
                                                primary
                                            </span>
                                        )}
                                        {s.is_archived && (
                                            <span className="rounded-full bg-amber-50 px-2 py-0.5 font-mono text-[10px] font-semibold text-amber-700">
                                                archived
                                            </span>
                                        )}
                                    </div>
                                    <div className="mt-0.5 font-mono text-[11px] text-slate-500">
                                        {s.domain}
                                        {s.path} · theme: {s.active_theme}
                                    </div>
                                    <label className="mt-1.5 flex items-center gap-1.5 text-slate-600">
                                        {megabytes(storageBytes[s.id] ?? 0)} used of
                                        <input
                                            type="number"
                                            min={1}
                                            aria-label={`Storage quota of ${s.name} in MB`}
                                            defaultValue={s.storage_quota_mb}
                                            onBlur={(e) => updateQuota(s, e.target)}
                                            onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()}
                                            className="w-20 rounded-md border border-slate-200 px-2 py-1"
                                        />
                                        MB
                                    </label>
                                </div>
                                {!s.is_primary && (
                                    <button
                                        type="button"
                                        onClick={() => toggleArchive(s)}
                                        className="rounded-lg border border-slate-200 px-3 py-1.5 font-semibold text-slate-700 hover:bg-slate-50"
                                    >
                                        {s.is_archived ? 'Restore Site' : 'Archive Site'}
                                    </button>
                                )}
                            </div>
                        ))}
                    </div>
                </section>
            </div>
        </AdminLayout>
    );
}
