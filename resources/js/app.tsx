import '../css/app.css';
import { createInertiaApp } from '@inertiajs/react';
import { echo } from '@inertiajs/react/echo';
import { configureEcho } from '@laravel/echo-react';

const reverbKey = import.meta.env.VITE_REVERB_APP_KEY as string | undefined;

if (reverbKey) {
    configureEcho({
        broadcaster: 'reverb',
        key: reverbKey,
        wsHost: (import.meta.env.VITE_REVERB_HOST as string | undefined) || window.location.hostname,
        wsPort: Number(import.meta.env.VITE_REVERB_PORT ?? 8080),
        wssPort: Number(import.meta.env.VITE_REVERB_PORT ?? 443),
        forceTLS: (import.meta.env.VITE_REVERB_SCHEME as string | undefined) === 'https',
        enabledTransports: ['ws', 'wss'],
        namespace: false,
    });
}

void createInertiaApp({
    serverHead: true,
    live: reverbKey ? echo() : undefined,
    progress: {
        color: '#1d6ce0',
    },
});
