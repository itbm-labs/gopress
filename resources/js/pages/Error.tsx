import { Link } from '@inertiajs/react';

interface Props {
    error: {
        status: number;
        message: string;
    };
}

export default function Error({ error }: Props) {
    return (
        <div className="flex min-h-screen flex-col items-center justify-center bg-slate-50 px-6 text-slate-900">
            <div className="max-w-md text-center">
                <p className="font-mono text-sm font-semibold tracking-widest text-brand-600 uppercase">
                    Error {error.status}
                </p>
                <h1 className="mt-2 text-2xl font-semibold tracking-tight text-slate-900">{error.message}</h1>
                <p className="mt-2 text-sm text-slate-500">
                    The page you requested could not be completed.
                </p>
                <div className="mt-6 flex items-center justify-center gap-3">
                    <Link
                        href="/"
                        className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white transition hover:bg-slate-800"
                    >
                        Return to site
                    </Link>
                    <Link
                        href="/admin"
                        className="rounded-lg border border-slate-200 bg-white px-4 py-2 text-sm font-medium text-slate-700 transition hover:bg-slate-100"
                    >
                        Open Admin
                    </Link>
                </div>
            </div>
        </div>
    );
}
