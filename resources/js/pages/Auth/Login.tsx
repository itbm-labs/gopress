import { Link, useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

interface LoginProps {
    registrationEnabled?: boolean;
}

export default function Login({ registrationEnabled = false }: LoginProps) {
    const form = useForm({
        email: '',
        password: '',
        remember: false,
    });

    const handleSubmit = (e: FormEvent) => {
        e.preventDefault();
        form.post('/login');
    };

    return (
        <div className="flex min-h-screen flex-col items-center justify-center bg-slate-50 px-4 py-12">
            <div className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-8 shadow-sm">
                <div className="mb-6 flex items-center gap-3">
                    <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-brand-600 font-mono text-base font-bold text-white">
                        GP
                    </span>
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight text-slate-900">Sign in to GoPress</h1>
                        <p className="text-xs text-slate-500">WordPress-compatible publishing powered by Go</p>
                    </div>
                </div>

                <form onSubmit={handleSubmit} className="space-y-4">
                    <div>
                        <label htmlFor="email" className="mb-1 block text-xs font-medium text-slate-700">
                            Email address
                        </label>
                        <input
                            id="email"
                            type="email"
                            autoComplete="email"
                            required
                            value={form.data.email}
                            onChange={(e) => form.setData('email', e.target.value)}
                            className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-500/20"
                            placeholder="admin@gopress.local"
                        />
                        {form.errors.email && <p className="mt-1 text-xs text-rose-600">{form.errors.email}</p>}
                    </div>

                    <div>
                        <label htmlFor="password" className="mb-1 block text-xs font-medium text-slate-700">
                            Password
                        </label>
                        <input
                            id="password"
                            type="password"
                            autoComplete="current-password"
                            required
                            value={form.data.password}
                            onChange={(e) => form.setData('password', e.target.value)}
                            className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-900 outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-500/20"
                        />
                        {form.errors.password && <p className="mt-1 text-xs text-rose-600">{form.errors.password}</p>}
                    </div>

                    <label className="flex items-center gap-2 text-xs text-slate-600">
                        <input
                            type="checkbox"
                            checked={form.data.remember}
                            onChange={(e) => form.setData('remember', e.target.checked)}
                            className="h-4 w-4 rounded border-slate-300 text-brand-600 focus:ring-brand-500"
                        />
                        Keep me signed in on this device
                    </label>

                    <button
                        type="submit"
                        disabled={form.processing}
                        className="w-full rounded-lg bg-brand-600 px-4 py-2.5 text-sm font-medium text-white shadow-xs transition hover:bg-brand-700 disabled:opacity-60"
                    >
                        {form.processing ? 'Signing in...' : 'Sign in'}
                    </button>
                </form>

                <div className="mt-6 flex items-center justify-between border-t border-slate-100 pt-4 text-xs text-slate-500">
                    <a href="/" className="hover:text-slate-900">
                        ← Back to site
                    </a>
                    {registrationEnabled && (
                        <Link href="/register" className="font-medium text-brand-600 hover:text-brand-700">
                            Create an account
                        </Link>
                    )}
                </div>
            </div>
        </div>
    );
}
