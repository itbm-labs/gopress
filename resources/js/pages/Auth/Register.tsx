import { Link, useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

export default function Register() {
    const form = useForm({
        name: '',
        username: '',
        email: '',
        password: '',
    });

    const handleSubmit = (e: FormEvent) => {
        e.preventDefault();
        form.post('/register');
    };

    return (
        <div className="flex min-h-screen flex-col items-center justify-center bg-slate-50 px-4 py-12">
            <div className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-8 shadow-sm">
                <div className="mb-6 flex items-center gap-3">
                    <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-brand-600 font-mono text-base font-bold text-white">
                        GP
                    </span>
                    <div>
                        <h1 className="text-xl font-semibold tracking-tight text-slate-900">Create your account</h1>
                        <p className="text-xs text-slate-500">Join this GoPress publishing site</p>
                    </div>
                </div>

                <form onSubmit={handleSubmit} className="space-y-4">
                    <div>
                        <label className="mb-1 block text-xs font-medium text-slate-700">Full name</label>
                        <input
                            type="text"
                            required
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                            className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-500/20"
                        />
                        {form.errors.name && <p className="mt-1 text-xs text-rose-600">{form.errors.name}</p>}
                    </div>

                    <div>
                        <label className="mb-1 block text-xs font-medium text-slate-700">Username (optional)</label>
                        <input
                            type="text"
                            value={form.data.username}
                            onChange={(e) => form.setData('username', e.target.value)}
                            className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-500/20"
                        />
                        {form.errors.username && <p className="mt-1 text-xs text-rose-600">{form.errors.username}</p>}
                    </div>

                    <div>
                        <label className="mb-1 block text-xs font-medium text-slate-700">Email address</label>
                        <input
                            type="email"
                            required
                            value={form.data.email}
                            onChange={(e) => form.setData('email', e.target.value)}
                            className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-500/20"
                        />
                        {form.errors.email && <p className="mt-1 text-xs text-rose-600">{form.errors.email}</p>}
                    </div>

                    <div>
                        <label className="mb-1 block text-xs font-medium text-slate-700">
                            Password (min 8 characters)
                        </label>
                        <input
                            type="password"
                            required
                            minLength={8}
                            value={form.data.password}
                            onChange={(e) => form.setData('password', e.target.value)}
                            className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-500/20"
                        />
                        {form.errors.password && <p className="mt-1 text-xs text-rose-600">{form.errors.password}</p>}
                    </div>

                    <button
                        type="submit"
                        disabled={form.processing}
                        className="w-full rounded-lg bg-brand-600 px-4 py-2.5 text-sm font-medium text-white shadow-xs transition hover:bg-brand-700 disabled:opacity-60"
                    >
                        {form.processing ? 'Creating account...' : 'Create account'}
                    </button>
                </form>

                <div className="mt-6 flex items-center justify-between border-t border-slate-100 pt-4 text-xs text-slate-500">
                    <a href="/" className="hover:text-slate-900">
                        ← Back to site
                    </a>
                    <Link href="/login" className="font-medium text-brand-600 hover:text-brand-700">
                        Already have an account?
                    </Link>
                </div>
            </div>
        </div>
    );
}
