import { router, useForm, usePage } from '@inertiajs/react';
import { Copy, KeyRound, Trash2, UserPlus } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import AdminLayout from '@/layouts/AdminLayout';
import type { ApplicationPassword, Scope, SharedProps, User } from '@/types/cms';

interface UsersIndexProps {
    canManageUsers: boolean;
    users: User[];
    roles: string[];
    applicationPasswords: ApplicationPassword[];
    scopes: Scope[];
}

export default function UsersIndex({ canManageUsers, users, roles, applicationPasswords, scopes }: UsersIndexProps) {
    const page = usePage<SharedProps>();
    const flash = page.flash as Record<string, unknown> | undefined;
    const newAppPassword = typeof flash?.newAppPassword === 'string' ? flash.newAppPassword : null;
    const [copied, setCopied] = useState(false);

    const userForm = useForm({
        name: '',
        username: '',
        email: '',
        password: '',
        role: 'author',
    });

    const tokenForm = useForm({
        label: '',
        scopes: ['*'],
    });
    const isLimited = !tokenForm.data.scopes.includes('*');

    const toggleScope = (name: string) => {
        const chosen = tokenForm.data.scopes;
        tokenForm.setData('scopes', chosen.includes(name) ? chosen.filter((s) => s !== name) : [...chosen, name]);
    };

    const createUser = (e: FormEvent) => {
        e.preventDefault();
        userForm.post('/admin/users', {
            onSuccess: () => userForm.reset('name', 'username', 'email', 'password'),
        });
    };

    const updateRole = (user: User, role: string) => {
        router.patch(`/admin/users/${user.id}`, { role, name: user.name });
    };

    const deleteUser = (user: User) => {
        if (
            !window.confirm(
                `Remove "${user.name}" (${user.email}) from this site? Their content on this site moves to your account. GoPress deletes their account if they have no other site.`,
            )
        )
            return;
        router.delete(`/admin/users/${user.id}`);
    };

    const createToken = (e: FormEvent) => {
        e.preventDefault();
        tokenForm.post('/admin/users/tokens', {
            onSuccess: () => tokenForm.reset(),
        });
    };

    const revokeToken = (id: number) => {
        if (!window.confirm('Revoke this Application Password? Clients using it will lose access.')) return;
        router.delete(`/admin/users/tokens/${id}`);
    };

    const copyToken = async () => {
        if (!newAppPassword) return;
        await navigator.clipboard.writeText(newAppPassword);
        setCopied(true);
        window.setTimeout(() => setCopied(false), 2000);
    };

    return (
        <AdminLayout
            title={canManageUsers ? 'Users & Application Passwords' : 'Application Passwords'}
            subtitle={
                canManageUsers
                    ? 'WordPress-compatible RBAC roles and SHA-256 hashed Bearer tokens for /api/v1'
                    : 'Your SHA-256 hashed Bearer tokens for /api/v1'
            }
        >
            {newAppPassword && (
                <div className="mb-6 rounded-xl border border-brand-300 bg-brand-50 p-4">
                    <div className="text-xs font-semibold text-brand-900">
                        New Application Password Generated (shown once — copy now)
                    </div>
                    <div className="mt-2 flex flex-wrap items-center gap-2">
                        <code className="rounded-lg border border-brand-200 bg-white px-3 py-1.5 font-mono text-xs text-slate-900 select-all">
                            {newAppPassword}
                        </code>
                        <button
                            type="button"
                            onClick={copyToken}
                            className="inline-flex items-center gap-1 rounded-lg bg-brand-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-brand-700"
                        >
                            <Copy className="h-3.5 w-3.5" />
                            {copied ? 'Copied!' : 'Copy Token'}
                        </button>
                    </div>
                </div>
            )}

            {canManageUsers && (
                <div className="mb-6 grid gap-6 lg:grid-cols-[1fr_340px]">
                    {/* Users Table */}
                    <section className="rounded-xl border border-slate-200 bg-white shadow-2xs">
                        <div className="border-b border-slate-100 px-5 py-3.5">
                            <h2 className="text-sm font-semibold text-slate-900">
                                Members of This Site ({users.length})
                            </h2>
                        </div>
                        <div className="overflow-x-auto">
                            <table className="w-full text-left text-xs">
                                <thead className="border-b border-slate-100 bg-slate-50/70 text-[11px] font-semibold tracking-wider text-slate-500 uppercase">
                                    <tr>
                                        <th className="px-4 py-2.5">User</th>
                                        <th className="px-4 py-2.5">Username</th>
                                        <th className="px-4 py-2.5">Role</th>
                                        <th className="px-4 py-2.5 text-right">Actions</th>
                                    </tr>
                                </thead>
                                <tbody className="divide-y divide-slate-100">
                                    {users.map((u) => (
                                        <tr key={u.id}>
                                            <td className="px-4 py-3">
                                                <div className="font-semibold text-slate-900">{u.name}</div>
                                                <div className="text-slate-500">{u.email}</div>
                                            </td>
                                            <td className="px-4 py-3 font-mono text-slate-600">@{u.username}</td>
                                            <td className="px-4 py-3">
                                                <select
                                                    value={u.role}
                                                    disabled={u.id === page.props.auth?.user.id}
                                                    onChange={(e) => updateRole(u, e.target.value)}
                                                    className="rounded-md border border-slate-200 px-2 py-1 text-xs disabled:bg-slate-50"
                                                >
                                                    {roles.map((role) => (
                                                        <option key={role} value={role}>
                                                            {role}
                                                        </option>
                                                    ))}
                                                </select>
                                            </td>
                                            <td className="px-4 py-3 text-right">
                                                {u.id !== page.props.auth?.user.id && (
                                                    <button
                                                        type="button"
                                                        onClick={() => deleteUser(u)}
                                                        className="rounded p-1 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                                                        title="Remove from this site"
                                                    >
                                                        <Trash2 className="h-4 w-4" />
                                                    </button>
                                                )}
                                            </td>
                                        </tr>
                                    ))}
                                </tbody>
                            </table>
                        </div>
                    </section>

                    {/* Add User Form */}
                    <form
                        onSubmit={createUser}
                        className="h-fit rounded-xl border border-slate-200 bg-white p-5 shadow-2xs"
                    >
                        <div className="mb-4 flex items-center gap-2">
                            <UserPlus className="h-4 w-4 text-brand-600" />
                            <h2 className="text-sm font-semibold text-slate-900">Invite / Add User</h2>
                        </div>
                        <p className="mb-3 text-xs text-slate-500">
                            If the email address already has an account, that account gets access to this site and keeps
                            its name and password.
                        </p>
                        <div className="space-y-3 text-xs">
                            <input
                                type="text"
                                required
                                placeholder="Full Name"
                                value={userForm.data.name}
                                onChange={(e) => userForm.setData('name', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                            />
                            <input
                                type="text"
                                required
                                placeholder="username"
                                value={userForm.data.username}
                                onChange={(e) => userForm.setData('username', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2 font-mono"
                            />
                            <input
                                type="email"
                                required
                                placeholder="email@example.com"
                                value={userForm.data.email}
                                onChange={(e) => userForm.setData('email', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                            />
                            <input
                                type="password"
                                required
                                minLength={8}
                                placeholder="Temporary password (min 8 chars)"
                                value={userForm.data.password}
                                onChange={(e) => userForm.setData('password', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                            />
                            <select
                                value={userForm.data.role}
                                onChange={(e) => userForm.setData('role', e.target.value)}
                                className="w-full rounded-lg border border-slate-200 px-2.5 py-2"
                            >
                                {roles.map((r) => (
                                    <option key={r} value={r}>
                                        {r}
                                    </option>
                                ))}
                            </select>
                            <button
                                type="submit"
                                disabled={userForm.processing}
                                className="w-full rounded-lg bg-brand-600 py-2 font-semibold text-white hover:bg-brand-700"
                            >
                                Add User
                            </button>
                        </div>
                    </form>
                </div>
            )}

            {/* Application Passwords */}
            <section className="rounded-xl border border-slate-200 bg-white p-5 shadow-2xs">
                <div className="mb-4 flex items-center gap-2">
                    <KeyRound className="h-4 w-4 text-brand-600" />
                    <div>
                        <h2 className="text-sm font-semibold text-slate-900">
                            Your Application Passwords (REST API v1)
                        </h2>
                        <p className="text-xs text-slate-500">
                            Authenticate headless clients with <code>Authorization: Bearer gp_...</code>
                        </p>
                    </div>
                </div>

                <form onSubmit={createToken} className="mb-4 space-y-3 text-xs">
                    <div className="flex flex-wrap gap-2">
                        <input
                            type="text"
                            required
                            value={tokenForm.data.label}
                            onChange={(e) => tokenForm.setData('label', e.target.value)}
                            placeholder="Token label (e.g. Astro Static Build, Mobile App)"
                            className="min-w-64 flex-1 rounded-lg border border-slate-200 px-3 py-2 text-xs"
                        />
                        <button
                            type="submit"
                            disabled={tokenForm.processing || tokenForm.data.scopes.length === 0}
                            className="rounded-lg bg-slate-900 px-4 py-2 text-xs font-semibold text-white hover:bg-slate-800 disabled:opacity-50"
                        >
                            Generate Token
                        </button>
                    </div>
                    <fieldset className="space-y-2">
                        <legend className="mb-1 font-semibold text-slate-900">Access</legend>
                        <label className="flex items-center gap-2 text-slate-700">
                            <input
                                type="radio"
                                name="access"
                                checked={!isLimited}
                                onChange={() => tokenForm.setData('scopes', ['*'])}
                            />
                            Full: everything that your role can do
                        </label>
                        <label className="flex items-center gap-2 text-slate-700">
                            <input
                                type="radio"
                                name="access"
                                checked={isLimited}
                                onChange={() => tokenForm.setData('scopes', [])}
                            />
                            Limited: public content, your profile, and only what you select
                        </label>
                        {isLimited && (
                            <div className="grid gap-2 rounded-lg border border-slate-200 bg-slate-50 p-3 sm:grid-cols-2">
                                {scopes.map((scope) => (
                                    <label key={scope.name} className="flex items-start gap-2">
                                        <input
                                            type="checkbox"
                                            className="mt-0.5"
                                            checked={tokenForm.data.scopes.includes(scope.name)}
                                            onChange={() => toggleScope(scope.name)}
                                        />
                                        <span>
                                            <code className="font-semibold text-slate-900">{scope.name}</code>
                                            <span className="block text-slate-500">{scope.description}</span>
                                        </span>
                                    </label>
                                ))}
                            </div>
                        )}
                    </fieldset>
                </form>

                <div className="divide-y divide-slate-100 text-xs">
                    {applicationPasswords.length === 0 ? (
                        <p className="py-4 text-slate-500">No active Application Passwords.</p>
                    ) : (
                        applicationPasswords.map((tok) => (
                            <div key={tok.id} className="flex items-center justify-between gap-4 py-2.5">
                                <div>
                                    <span className="font-semibold text-slate-900">{tok.label}</span>
                                    <span className="ml-2 rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                                        {tok.token_prefix}…
                                    </span>
                                    <div className="mt-0.5 text-slate-500">
                                        {tok.scopes?.includes('*')
                                            ? 'Full access'
                                            : tok.scopes?.join(', ') || 'No scopes'}
                                    </div>
                                </div>
                                <div className="flex items-center gap-3 text-slate-400">
                                    <span>
                                        {tok.last_used_at
                                            ? `Last used ${new Date(tok.last_used_at).toLocaleDateString()}`
                                            : 'Never used'}
                                    </span>
                                    <button
                                        type="button"
                                        onClick={() => revokeToken(tok.id)}
                                        className="font-semibold text-rose-600 hover:underline"
                                    >
                                        Revoke
                                    </button>
                                </div>
                            </div>
                        ))
                    )}
                </div>
            </section>
        </AdminLayout>
    );
}
