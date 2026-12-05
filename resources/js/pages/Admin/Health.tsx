import { Deferred, router } from '@inertiajs/react';
import { Activity, CheckCircle2, Cpu, Database, RefreshCw, XCircle } from 'lucide-react';
import AdminLayout from '@/layouts/AdminLayout';
import type { PluginHealth } from '@/types/cms';

interface Diagnostics {
    go_version: string;
    laravel_version: string;
    goroutines: number;
    memory_alloc_mb: number;
    db_ok: boolean;
    db_latency_ms: number;
    cache_store: string;
    cache_ok: boolean;
    cache_latency_ms: number;
    queue_connection: string;
    queued_jobs: number;
    failed_jobs: number;
    plugins: PluginHealth[];
}

interface HealthProps {
    diagnostics?: Diagnostics;
}

export default function Health({ diagnostics }: HealthProps) {
    return (
        <AdminLayout
            title="Site Health"
            subtitle="Real-time Go runtime, database, cache, queue, and out-of-process gRPC plugin telemetry"
            actions={
                <button
                    type="button"
                    onClick={() => router.reload({ only: ['diagnostics'] })}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 hover:bg-slate-50"
                >
                    <RefreshCw className="h-3.5 w-3.5" />
                    Re-run Checks
                </button>
            }
        >
            <Deferred
                data="diagnostics"
                fallback={
                    <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                        {[0, 1, 2, 3].map((i) => (
                            <div
                                key={i}
                                className="h-28 animate-pulse rounded-xl border border-slate-200 bg-white p-5"
                            />
                        ))}
                    </div>
                }
            >
                {diagnostics && (
                    <div className="space-y-6">
                        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                            <div className="rounded-xl border border-slate-200 bg-white p-5 shadow-2xs">
                                <div className="flex items-center justify-between text-xs text-slate-500">
                                    <span>Go Runtime</span>
                                    <Cpu className="h-4 w-4 text-brand-600" />
                                </div>
                                <div className="mt-2 font-mono text-lg font-semibold text-slate-900">
                                    {diagnostics.go_version}
                                </div>
                                <div className="mt-1 font-mono text-[11px] text-slate-500">
                                    Laravel Go {diagnostics.laravel_version} · {diagnostics.goroutines} goroutines ·{' '}
                                    {diagnostics.memory_alloc_mb.toFixed(1)} MB
                                </div>
                            </div>

                            <div className="rounded-xl border border-slate-200 bg-white p-5 shadow-2xs">
                                <div className="flex items-center justify-between text-xs text-slate-500">
                                    <span>Database</span>
                                    {diagnostics.db_ok ? (
                                        <CheckCircle2 className="h-4 w-4 text-emerald-600" />
                                    ) : (
                                        <XCircle className="h-4 w-4 text-rose-600" />
                                    )}
                                </div>
                                <div className="mt-2 text-lg font-semibold text-slate-900">
                                    {diagnostics.db_ok ? 'Healthy' : 'Error'}
                                </div>
                                <div className="mt-1 font-mono text-[11px] text-slate-500">
                                    Query ping: {diagnostics.db_latency_ms.toFixed(2)} ms
                                </div>
                            </div>

                            <div className="rounded-xl border border-slate-200 bg-white p-5 shadow-2xs">
                                <div className="flex items-center justify-between text-xs text-slate-500">
                                    <span>Cache ({diagnostics.cache_store || 'default'})</span>
                                    {diagnostics.cache_ok ? (
                                        <CheckCircle2 className="h-4 w-4 text-emerald-600" />
                                    ) : (
                                        <XCircle className="h-4 w-4 text-amber-600" />
                                    )}
                                </div>
                                <div className="mt-2 text-lg font-semibold text-slate-900">
                                    {diagnostics.cache_ok ? 'Operational' : 'Degraded'}
                                </div>
                                <div className="mt-1 font-mono text-[11px] text-slate-500">
                                    Round-trip: {diagnostics.cache_latency_ms.toFixed(2)} ms
                                </div>
                            </div>

                            <div className="rounded-xl border border-slate-200 bg-white p-5 shadow-2xs">
                                <div className="flex items-center justify-between text-xs text-slate-500">
                                    <span>Queue ({diagnostics.queue_connection})</span>
                                    <Database className="h-4 w-4 text-brand-600" />
                                </div>
                                <div className="mt-2 text-lg font-semibold text-slate-900">
                                    {diagnostics.queued_jobs} pending
                                </div>
                                <div className="mt-1 font-mono text-[11px] text-slate-500">
                                    {diagnostics.failed_jobs} failed jobs
                                </div>
                            </div>
                        </div>

                        <section className="rounded-xl border border-slate-200 bg-white shadow-2xs">
                            <div className="flex items-center gap-2 border-b border-slate-100 px-5 py-3.5">
                                <Activity className="h-4 w-4 text-brand-600" />
                                <h2 className="text-sm font-semibold text-slate-900">
                                    Active gRPC Plugin Subprocesses
                                </h2>
                            </div>
                            <div className="overflow-x-auto">
                                <table className="w-full text-left text-xs">
                                    <thead className="border-b border-slate-100 bg-slate-50/70 text-[11px] font-semibold tracking-wider text-slate-500 uppercase">
                                        <tr>
                                            <th className="px-4 py-2.5">Plugin</th>
                                            <th className="px-4 py-2.5">Status</th>
                                            <th className="px-4 py-2.5">RPCs</th>
                                            <th className="px-4 py-2.5">Errors</th>
                                            <th className="px-4 py-2.5">Avg Latency</th>
                                            <th className="px-4 py-2.5">Crashes</th>
                                        </tr>
                                    </thead>
                                    <tbody className="divide-y divide-slate-100">
                                        {diagnostics.plugins.length === 0 ? (
                                            <tr>
                                                <td colSpan={6} className="px-4 py-6 text-center text-slate-500">
                                                    No active plugin subprocesses running.
                                                </td>
                                            </tr>
                                        ) : (
                                            diagnostics.plugins.map((p) => (
                                                <tr key={p.id}>
                                                    <td className="px-4 py-3">
                                                        <div className="font-semibold text-slate-900">{p.name}</div>
                                                        <div className="font-mono text-[11px] text-slate-400">
                                                            {p.id} v{p.version}
                                                        </div>
                                                    </td>
                                                    <td className="px-4 py-3">
                                                        <span
                                                            className={`rounded-full px-2 py-0.5 font-mono text-[10px] font-semibold ${
                                                                p.running
                                                                    ? 'bg-emerald-50 text-emerald-700'
                                                                    : 'bg-rose-50 text-rose-700'
                                                            }`}
                                                        >
                                                            {p.running ? 'healthy' : 'stopped'}
                                                        </span>
                                                    </td>
                                                    <td className="px-4 py-3 font-mono">{p.rpc_count}</td>
                                                    <td className="px-4 py-3 font-mono">{p.rpc_errors}</td>
                                                    <td className="px-4 py-3 font-mono">
                                                        {p.avg_latency_ms.toFixed(2)} ms
                                                    </td>
                                                    <td className="px-4 py-3 font-mono">{p.crash_count}</td>
                                                </tr>
                                            ))
                                        )}
                                    </tbody>
                                </table>
                            </div>
                        </section>
                    </div>
                )}
            </Deferred>
        </AdminLayout>
    );
}
