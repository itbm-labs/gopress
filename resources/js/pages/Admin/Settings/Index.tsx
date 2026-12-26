import { router, useForm } from '@inertiajs/react';
import { Download, Save, ShieldCheck, Trash2, Upload, Webhook as WebhookIcon } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import AdminLayout from '@/layouts/AdminLayout';
import type { Post, PrivacyRequest, Site, Webhook } from '@/types/cms';

interface SettingsIndexProps {
    site: Site;
    pages: Post[];
    webhooks: Webhook[];
    privacyRequests: PrivacyRequest[];
}

const PERMALINK_PRESETS = [
    { value: '/%postname%/', label: 'Post name (/%postname%/)' },
    { value: '/%year%/%monthnum%/%day%/%postname%/', label: 'Day and name' },
    { value: '/%year%/%monthnum%/%postname%/', label: 'Month and name' },
    { value: '/archives/%post_id%', label: 'Numeric (/archives/%post_id%)' },
    { value: 'plain', label: 'Plain (/?p=123)' },
];

export default function SettingsIndex({ site, pages, webhooks, privacyRequests }: SettingsIndexProps) {
    const [tab, setTab] = useState<'general' | 'webhooks' | 'wxr' | 'privacy'>('general');

    const settingsForm = useForm({
        name: site.name || '',
        tagline: site.tagline || '',
        locale: site.locale || 'en_US',
        timezone: site.timezone || 'UTC',
        permalink_structure: site.permalink_structure || '/%postname%/',
        posts_per_page: site.posts_per_page || 10,
        comments_enabled: Boolean(site.comments_enabled),
        comment_moderation: Boolean(site.comment_moderation),
        registration_enabled: Boolean(site.registration_enabled),
        homepage_mode: site.settings?.homepage_mode || 'posts',
        homepage_post_id: site.settings?.homepage_post_id || 0,
        robots_txt: site.settings?.robots_txt || '',
        seo_title_suffix: site.settings?.seo_title_suffix || '',
        default_og_image: site.settings?.default_og_image || '',
    });

    const webhookForm = useForm({
        name: '',
        url: '',
        secret: '',
        events: ['post.published', 'comment.created'],
    });

    const wxrForm = useForm<{ file: File | null }>({ file: null });

    const privacyForm = useForm({
        email: '',
        request_type: 'export',
    });

    const saveSettings = (e: FormEvent) => {
        e.preventDefault();
        settingsForm.put('/admin/settings');
    };

    const createWebhook = (e: FormEvent) => {
        e.preventDefault();
        webhookForm.post('/admin/settings/webhooks', {
            onSuccess: () => webhookForm.reset('name', 'url', 'secret'),
        });
    };

    const deleteWebhook = (id: number) => {
        if (!window.confirm('Delete this outgoing webhook?')) return;
        router.delete(`/admin/settings/webhooks/${id}`);
    };

    const uploadWXR = (e: FormEvent) => {
        e.preventDefault();
        if (!wxrForm.data.file) return;
        wxrForm.post('/admin/settings/import-wxr', {
            forceFormData: true,
            onSuccess: () => wxrForm.reset(),
        });
    };

    const startPrivacy = (e: FormEvent) => {
        e.preventDefault();
        privacyForm.post('/admin/settings/privacy', {
            onSuccess: () => privacyForm.reset('email'),
        });
    };

    return (
        <AdminLayout
            title="Settings"
            subtitle="Site configuration, permalinks, outgoing webhooks, WXR 1.2 migration, and GDPR workflows"
        >
            <div className="mb-5 flex flex-wrap gap-2">
                {[
                    { id: 'general', label: 'General, Reading & SEO' },
                    { id: 'webhooks', label: `Webhooks (${webhooks.length})` },
                    { id: 'wxr', label: 'WXR 1.2 Import / Export' },
                    { id: 'privacy', label: 'GDPR Privacy' },
                ].map((item) => (
                    <button
                        key={item.id}
                        type="button"
                        onClick={() => setTab(item.id as typeof tab)}
                        className={`rounded-lg px-3.5 py-2 text-xs font-semibold transition ${
                            tab === item.id
                                ? 'bg-slate-900 text-white'
                                : 'border border-slate-200 bg-white text-slate-700 hover:bg-slate-100'
                        }`}
                    >
                        {item.label}
                    </button>
                ))}
            </div>

            {tab === 'general' && (
                <form
                    onSubmit={saveSettings}
                    className="space-y-6 rounded-xl border border-slate-200 bg-white p-6 shadow-2xs text-xs"
                >
                    <div className="grid gap-4 sm:grid-cols-2">
                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Site Title</label>
                            <input
                                type="text"
                                required
                                value={settingsForm.data.name}
                                onChange={(e) => settingsForm.setData('name', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-3 py-2"
                            />
                        </div>
                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Tagline</label>
                            <input
                                type="text"
                                value={settingsForm.data.tagline}
                                onChange={(e) => settingsForm.setData('tagline', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-3 py-2"
                            />
                        </div>
                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Permalink Structure</label>
                            <select
                                value={settingsForm.data.permalink_structure}
                                onChange={(e) => settingsForm.setData('permalink_structure', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-3 py-2 font-mono"
                            >
                                {PERMALINK_PRESETS.map((p) => (
                                    <option key={p.value} value={p.value}>
                                        {p.label}
                                    </option>
                                ))}
                            </select>
                        </div>
                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Posts Per Page</label>
                            <input
                                type="number"
                                min={1}
                                max={100}
                                value={settingsForm.data.posts_per_page}
                                onChange={(e) => settingsForm.setData('posts_per_page', Number(e.target.value))}
                                className="w-full rounded-lg border border-slate-200 px-3 py-2"
                            />
                        </div>
                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">Homepage Display</label>
                            <select
                                value={settingsForm.data.homepage_mode}
                                onChange={(e) => settingsForm.setData('homepage_mode', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-3 py-2"
                            >
                                <option value="posts">Your latest posts</option>
                                <option value="page">A static page</option>
                            </select>
                        </div>
                        {settingsForm.data.homepage_mode === 'page' && (
                            <div>
                                <label className="mb-1 block font-semibold text-slate-700">Homepage Static Page</label>
                                <select
                                    value={settingsForm.data.homepage_post_id}
                                    onChange={(e) => settingsForm.setData('homepage_post_id', Number(e.target.value))}
                                    className="w-full rounded-lg border border-slate-200 px-3 py-2"
                                >
                                    <option value={0}>Select a published page...</option>
                                    {pages.map((p) => (
                                        <option key={p.id} value={p.id}>
                                            {p.title}
                                        </option>
                                    ))}
                                </select>
                            </div>
                        )}
                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">SEO Title Suffix</label>
                            <input
                                type="text"
                                value={settingsForm.data.seo_title_suffix}
                                onChange={(e) => settingsForm.setData('seo_title_suffix', e.target.value)}
                                placeholder={` — ${site.name}`}
                                className="w-full rounded-lg border border-slate-200 px-3 py-2"
                            />
                        </div>
                        <div>
                            <label className="mb-1 block font-semibold text-slate-700">
                                Default OpenGraph Image URL
                            </label>
                            <input
                                type="text"
                                value={settingsForm.data.default_og_image}
                                onChange={(e) => settingsForm.setData('default_og_image', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-3 py-2 font-mono"
                            />
                        </div>
                    </div>

                    <div className="flex flex-wrap gap-6 border-t border-slate-100 pt-4">
                        <label className="flex items-center gap-2 font-medium text-slate-700">
                            <input
                                type="checkbox"
                                checked={settingsForm.data.comments_enabled}
                                onChange={(e) => settingsForm.setData('comments_enabled', e.target.checked)}
                            />
                            Allow public comments
                        </label>
                        <label className="flex items-center gap-2 font-medium text-slate-700">
                            <input
                                type="checkbox"
                                checked={settingsForm.data.comment_moderation}
                                onChange={(e) => settingsForm.setData('comment_moderation', e.target.checked)}
                            />
                            Hold new comments for moderation
                        </label>
                        <label className="flex items-center gap-2 font-medium text-slate-700">
                            <input
                                type="checkbox"
                                checked={settingsForm.data.registration_enabled}
                                onChange={(e) => settingsForm.setData('registration_enabled', e.target.checked)}
                            />
                            Anyone can register (`/register`)
                        </label>
                    </div>

                    <div>
                        <label className="mb-1 block font-semibold text-slate-700">Custom `robots.txt`</label>
                        <textarea
                            rows={4}
                            value={settingsForm.data.robots_txt}
                            onChange={(e) => settingsForm.setData('robots_txt', e.target.value)}
                            placeholder="Leave blank to use the default GoPress robots.txt with /sitemap.xml"
                            className="w-full rounded-lg border border-slate-200 bg-slate-50 p-3 font-mono text-xs"
                        />
                    </div>

                    <div className="flex justify-end">
                        <button
                            type="submit"
                            disabled={settingsForm.processing}
                            className="inline-flex items-center gap-1.5 rounded-lg bg-brand-600 px-4 py-2 font-semibold text-white hover:bg-brand-700"
                        >
                            <Save className="h-3.5 w-3.5" />
                            Save Settings
                        </button>
                    </div>
                </form>
            )}

            {tab === 'webhooks' && (
                <div className="grid gap-6 lg:grid-cols-[340px_1fr]">
                    <form
                        onSubmit={createWebhook}
                        className="h-fit space-y-3 rounded-xl border border-slate-200 bg-white p-5 text-xs shadow-2xs"
                    >
                        <div className="flex items-center gap-2 font-semibold text-slate-900">
                            <WebhookIcon className="h-4 w-4 text-brand-600" />
                            Add Outgoing Webhook
                        </div>
                        <input
                            type="text"
                            required
                            placeholder="Webhook Name (e.g. Deploy Hook)"
                            value={webhookForm.data.name}
                            onChange={(e) => webhookForm.setData('name', e.target.value)}
                            className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                        />
                        <input
                            type="url"
                            required
                            placeholder="https://example.com/webhooks/gopress"
                            value={webhookForm.data.url}
                            onChange={(e) => webhookForm.setData('url', e.target.value)}
                            className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono"
                        />
                        <input
                            type="text"
                            placeholder="HMAC-SHA256 Signing Secret"
                            value={webhookForm.data.secret}
                            onChange={(e) => webhookForm.setData('secret', e.target.value)}
                            className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono"
                        />
                        <button
                            type="submit"
                            disabled={webhookForm.processing}
                            className="w-full rounded-lg bg-brand-600 py-2 font-semibold text-white hover:bg-brand-700"
                        >
                            Create Webhook
                        </button>
                    </form>

                    <div className="rounded-xl border border-slate-200 bg-white shadow-2xs">
                        <div className="border-b border-slate-100 px-5 py-3.5 text-sm font-semibold text-slate-900">
                            Configured Webhooks
                        </div>
                        <div className="divide-y divide-slate-100 text-xs">
                            {webhooks.length === 0 ? (
                                <p className="p-5 text-slate-500">No outgoing webhooks configured.</p>
                            ) : (
                                webhooks.map((wh) => (
                                    <div key={wh.id} className="flex items-center justify-between gap-4 px-5 py-3.5">
                                        <div className="min-w-0">
                                            <div className="font-semibold text-slate-900">{wh.name}</div>
                                            <div className="truncate font-mono text-[11px] text-slate-500">
                                                {wh.url}
                                            </div>
                                            <div className="mt-1 flex flex-wrap gap-1">
                                                {(wh.events ?? []).map((ev) => (
                                                    <span
                                                        key={ev}
                                                        className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] text-slate-600"
                                                    >
                                                        {ev}
                                                    </span>
                                                ))}
                                            </div>
                                        </div>
                                        <button
                                            type="button"
                                            onClick={() => deleteWebhook(wh.id)}
                                            className="rounded p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                                        >
                                            <Trash2 className="h-4 w-4" />
                                        </button>
                                    </div>
                                ))
                            )}
                        </div>
                    </div>
                </div>
            )}

            {tab === 'wxr' && (
                <div className="grid gap-6 md:grid-cols-2">
                    <form onSubmit={uploadWXR} className="rounded-xl border border-slate-200 bg-white p-6 shadow-2xs">
                        <h2 className="text-sm font-semibold text-slate-900">Import WordPress WXR 1.2 XML</h2>
                        <p className="mt-1 text-xs text-slate-500">
                            Upload a standard WordPress export file. Authors, taxonomies, posts, pages, meta, and
                            comments are imported asynchronously on the queue.
                        </p>
                        <input
                            type="file"
                            accept=".xml,application/xml,text/xml"
                            required
                            onChange={(e) => wxrForm.setData('file', e.target.files?.[0] ?? null)}
                            className="mt-4 w-full rounded-lg border border-dashed border-slate-300 bg-slate-50 px-3 py-3 text-xs"
                        />
                        <button
                            type="submit"
                            disabled={wxrForm.processing || !wxrForm.data.file}
                            className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-brand-600 px-4 py-2 text-xs font-semibold text-white hover:bg-brand-700 disabled:opacity-50"
                        >
                            <Upload className="h-3.5 w-3.5" />
                            Queue WXR Import
                        </button>
                    </form>

                    <div className="rounded-xl border border-slate-200 bg-white p-6 shadow-2xs">
                        <h2 className="text-sm font-semibold text-slate-900">Export Site to WXR 1.2 XML</h2>
                        <p className="mt-1 text-xs text-slate-500">
                            Download a complete WordPress-compatible WXR 1.2 XML snapshot of this site for portability
                            or backup.
                        </p>
                        <a
                            href="/admin/settings/export-wxr"
                            className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-slate-900 px-4 py-2 text-xs font-semibold text-white hover:bg-slate-800"
                        >
                            <Download className="h-3.5 w-3.5" />
                            Download WXR Export (.xml)
                        </a>
                    </div>
                </div>
            )}

            {tab === 'privacy' && (
                <div className="grid gap-6 lg:grid-cols-[340px_1fr]">
                    <form
                        onSubmit={startPrivacy}
                        className="h-fit space-y-3 rounded-xl border border-slate-200 bg-white p-5 text-xs shadow-2xs"
                    >
                        <div className="flex items-center gap-2 font-semibold text-slate-900">
                            <ShieldCheck className="h-4 w-4 text-brand-600" />
                            Start GDPR Durable Workflow
                        </div>
                        <input
                            type="email"
                            required
                            value={privacyForm.data.email}
                            onChange={(e) => privacyForm.setData('email', e.target.value)}
                            placeholder="user@example.com"
                            className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                        />
                        <select
                            value={privacyForm.data.request_type}
                            onChange={(e) => privacyForm.setData('request_type', e.target.value)}
                            className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                        >
                            <option value="export">Export Personal Data (ZIP Archive)</option>
                            <option value="erase">Erase / Anonymize Personal Data</option>
                        </select>
                        <button
                            type="submit"
                            disabled={privacyForm.processing}
                            className="w-full rounded-lg bg-brand-600 py-2 font-semibold text-white hover:bg-brand-700"
                        >
                            Launch Workflow
                        </button>
                    </form>

                    <div className="rounded-xl border border-slate-200 bg-white shadow-2xs">
                        <div className="border-b border-slate-100 px-5 py-3.5 text-sm font-semibold text-slate-900">
                            Recent Privacy Requests
                        </div>
                        <div className="divide-y divide-slate-100 text-xs">
                            {privacyRequests.length === 0 ? (
                                <p className="p-5 text-slate-500">No GDPR requests recorded yet.</p>
                            ) : (
                                privacyRequests.map((req) => (
                                    <div key={req.id} className="flex items-center justify-between gap-4 px-5 py-3">
                                        <div>
                                            <div className="font-semibold text-slate-900">{req.email}</div>
                                            <div className="font-mono text-[11px] text-slate-500">
                                                {req.request_type} · {new Date(req.created_at).toLocaleString()}
                                            </div>
                                        </div>
                                        {req.download_url && (
                                            <a
                                                href={req.download_url}
                                                className="ml-auto inline-flex items-center gap-1 font-semibold text-brand-600 hover:underline"
                                            >
                                                <Download className="h-3.5 w-3.5" />
                                                Download
                                            </a>
                                        )}
                                        <span className="rounded-full bg-slate-100 px-2.5 py-0.5 font-mono text-[11px] text-slate-700">
                                            {req.status}
                                        </span>
                                    </div>
                                ))
                            )}
                        </div>
                    </div>
                </div>
            )}
        </AdminLayout>
    );
}
