import { router } from '@inertiajs/react';
import { Activity, Plug, Power, Shield } from 'lucide-react';
import AdminLayout from '@/layouts/AdminLayout';
import type { PluginInfo } from '@/types/cms';

interface PluginsIndexProps {
    plugins: PluginInfo[];
}

export default function PluginsIndex({ plugins }: PluginsIndexProps) {
    const toggle = (plugin: PluginInfo) => {
        if (plugin.active) {
            router.post('/admin/plugins/deactivate', { plugin_id: plugin.id });
        } else {
            router.post('/admin/plugins/activate', { plugin_id: plugin.id });
        }
    };

    return (
        <AdminLayout
            title="Plugins (Out-of-Process gRPC)"
            subtitle="Crash-isolated plugins via HashiCorp go-plugin with hot activation and per-plugin RBAC permissions"
        >
            {plugins.length === 0 ? (
                <div className="rounded-xl border border-slate-200 bg-white px-6 py-14 text-center">
                    <Plug className="mx-auto h-10 w-10 text-slate-300" />
                    <h2 className="mt-3 text-sm font-semibold text-slate-800">No plugin binaries installed yet</h2>
                    <p className="mx-auto mt-1 max-w-md text-xs text-slate-500">
                        Install a compiled plugin directory containing <code>manifest.json</code> into{' '}
                        <code>./plugins/</code> or run <code>./gopress plugin:install ./path/to/plugin</code>.
                    </p>
                </div>
            ) : (
                <div className="space-y-4">
                    {plugins.map((plugin) => (
                        <div key={plugin.id} className="rounded-xl border border-slate-200 bg-white p-5 shadow-2xs">
                            <div className="flex flex-wrap items-start justify-between gap-4">
                                <div className="min-w-0 flex-1">
                                    <div className="flex flex-wrap items-center gap-2">
                                        <h2 className="text-base font-semibold text-slate-900">{plugin.name}</h2>
                                        <span className="font-mono text-xs text-slate-400">
                                            {plugin.id} · v{plugin.version}
                                        </span>
                                        <span
                                            className={`rounded-full px-2.5 py-0.5 font-mono text-[11px] font-semibold ${
                                                plugin.running
                                                    ? 'bg-emerald-50 text-emerald-700'
                                                    : 'bg-slate-100 text-slate-600'
                                            }`}
                                        >
                                            {plugin.running ? 'running (gRPC)' : 'inactive'}
                                        </span>
                                    </div>
                                    {plugin.description && (
                                        <p className="mt-1.5 text-xs text-slate-600">{plugin.description}</p>
                                    )}

                                    <div className="mt-3 flex flex-wrap gap-2 text-[11px]">
                                        {(plugin.permissions ?? []).map((perm) => (
                                            <span
                                                key={perm}
                                                className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 font-mono text-slate-600"
                                            >
                                                <Shield className="h-3 w-3 text-brand-600" />
                                                {perm}
                                            </span>
                                        ))}
                                        {(plugin.hooks?.blocks ?? []).map((blk) => (
                                            <span
                                                key={blk}
                                                className="rounded-md bg-brand-50 px-2 py-0.5 font-mono text-brand-700"
                                            >
                                                block:{blk}
                                            </span>
                                        ))}
                                        {(plugin.hooks?.shortcodes ?? []).map((sc) => (
                                            <span
                                                key={sc}
                                                className="rounded-md bg-indigo-50 px-2 py-0.5 font-mono text-indigo-700"
                                            >
                                                [{sc}]
                                            </span>
                                        ))}
                                    </div>

                                    {plugin.health && (
                                        <div className="mt-3 flex flex-wrap items-center gap-4 border-t border-slate-100 pt-2.5 font-mono text-[11px] text-slate-500">
                                            <span className="inline-flex items-center gap-1 text-slate-700">
                                                <Activity className="h-3.5 w-3.5 text-emerald-600" />
                                                RPCs: {plugin.health.rpc_count}
                                            </span>
                                            <span>Errors: {plugin.health.rpc_errors}</span>
                                            <span>
                                                Avg Latency: {plugin.health.avg_latency_ms.toFixed(2)}
                                                ms
                                            </span>
                                            <span>Crashes: {plugin.health.crash_count}</span>
                                        </div>
                                    )}
                                </div>

                                <button
                                    type="button"
                                    onClick={() => toggle(plugin)}
                                    className={`inline-flex shrink-0 items-center gap-1.5 rounded-lg px-3.5 py-2 text-xs font-semibold transition ${
                                        plugin.active
                                            ? 'border border-rose-200 bg-rose-50 text-rose-700 hover:bg-rose-100'
                                            : 'bg-brand-600 text-white hover:bg-brand-700'
                                    }`}
                                >
                                    <Power className="h-3.5 w-3.5" />
                                    {plugin.active ? 'Deactivate' : 'Activate'}
                                </button>
                            </div>
                        </div>
                    ))}
                </div>
            )}
        </AdminLayout>
    );
}
