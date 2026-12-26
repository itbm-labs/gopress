export interface SharedSite {
    id: number;
    name: string;
    domain: string;
    active_theme: string;
}

export interface User {
    id: number;
    name: string;
    username: string;
    email: string;
    role: string;
    bio?: string;
    avatar_url?: string;
    locale?: string;
    capabilities?: string[];
    created_at: string;
    updated_at: string;
}

export interface SharedProps {
    name?: string;
    status?: string | null;
    errors?: Record<string, string>;
    site?: SharedSite;
    auth?: {
        user: User;
        capabilities: string[];
    };
    [key: string]: unknown;
}

export interface SiteSettings {
    homepage_mode?: string;
    homepage_post_id?: number;
    blog_page_post_id?: number;
    robots_txt?: string;
    custom_css?: string;
    theme_overrides?: Record<string, string>;
    seo_title_suffix?: string;
    default_og_image?: string;
    xmlrpc_enabled?: boolean;
}

export interface Site {
    id: number;
    domain: string;
    path: string;
    name: string;
    tagline: string;
    locale: string;
    timezone: string;
    active_theme: string;
    permalink_structure: string;
    posts_per_page: number;
    comments_enabled: boolean;
    comment_moderation: boolean;
    registration_enabled: boolean;
    is_primary: boolean;
    is_archived: boolean;
    storage_quota_mb: number;
    settings: SiteSettings;
    created_at: string;
    updated_at: string;
}

export type JsonPrimitive = string | number | boolean | null;
export type JsonValue = JsonPrimitive | JsonValue[] | { [key: string]: JsonValue };
export type JsonObject = { [key: string]: JsonValue };

export function metaStr(meta: JsonObject | undefined, key: string, fallback = ''): string {
    const value = meta?.[key];
    return typeof value === 'string' ? value : fallback;
}

export interface BlockNode {
    instance_id: string;
    block_type: string;
    attributes?: JsonObject;
    inner_blocks?: BlockNode[];
    locked?: boolean;
}

export interface BlockDefinition {
    type: string;
    title: string;
    category: string;
    description: string;
    dynamic?: boolean;
    plugin_id?: string;
    defaults?: JsonObject;
}

export interface PostSEO {
    title?: string;
    description?: string;
    canonical?: string;
    og_image?: string;
    noindex?: boolean;
    schema_type?: string;
}

export interface Post {
    id: number;
    site_id: number;
    author_id: number;
    parent_id?: number | null;
    featured_media_id?: number | null;
    post_type: string;
    status: string;
    slug: string;
    title: string;
    excerpt: string;
    content_blocks: BlockNode[];
    content_html: string;
    meta: JsonObject;
    seo: PostSEO;
    template: string;
    mime_type: string;
    menu_order: number;
    comment_status: string;
    comment_count: number;
    locked_by?: number | null;
    locked_at?: string | null;
    published_at?: string | null;
    trashed_at?: string | null;
    created_at: string;
    updated_at: string;
    author?: User;
    featured_media?: Post;
    locked_by_user?: User;
    terms?: Term[];
}

export interface PostRevision {
    id: number;
    post_id: number;
    author_id: number;
    title: string;
    excerpt: string;
    content_blocks: BlockNode[];
    is_autosave: boolean;
    created_at: string;
    updated_at: string;
    author?: User;
}

export interface PostLockState {
    locked_by?: number | null;
    locked_name?: string;
    locked_at?: string | null;
}

export interface Taxonomy {
    id: number;
    site_id: number;
    slug: string;
    label: string;
    hierarchical: boolean;
    public: boolean;
    post_types: string[];
    rewrite_slug: string;
    terms?: Term[];
}

export interface Term {
    id: number;
    site_id: number;
    taxonomy_id: number;
    parent_id?: number | null;
    name: string;
    slug: string;
    description: string;
    count: number;
}

export interface MenuItem {
    id: string;
    label: string;
    url: string;
    type: string;
    object_id?: number;
    target?: string;
    children?: MenuItem[];
}

export interface Menu {
    id: number;
    site_id: number;
    name: string;
    slug: string;
    location: string;
    items: MenuItem[];
}

export interface Comment {
    id: number;
    site_id: number;
    post_id: number;
    parent_id?: number | null;
    user_id?: number | null;
    author_name: string;
    author_email: string;
    author_url?: string;
    content: string;
    status: string;
    created_at: string;
    post?: Post;
    user?: User;
}

export interface ThemeJSON {
    slug: string;
    name: string;
    version: string;
    author?: string;
    description?: string;
    parent?: string;
    settings?: {
        colors?: Record<string, string>;
        typography?: Record<string, string>;
        spacing?: Record<string, string>;
        layout?: Record<string, string>;
    };
}

export interface PluginHealth {
    id: string;
    name: string;
    version: string;
    running: boolean;
    crash_count: number;
    rpc_count: number;
    rpc_errors: number;
    avg_latency_ms: number;
}

export interface PluginInfo {
    id: string;
    name: string;
    version: string;
    author?: string;
    description?: string;
    permissions?: string[];
    hooks?: {
        filters?: string[];
        actions?: string[];
        shortcodes?: string[];
        blocks?: string[];
    };
    post_types?: Array<{ slug: string; label: string; rewrite_slug?: string }>;
    active: boolean;
    running: boolean;
    health?: PluginHealth | null;
}

export interface Scope {
    name: string;
    description: string;
}

export interface ApplicationPassword {
    id: number;
    user_id: number;
    label: string;
    token_prefix: string;
    scopes: string[] | null;
    last_used_at?: string | null;
    created_at: string;
}

export interface Webhook {
    id: number;
    site_id: number;
    name: string;
    url: string;
    events: string[];
    active: boolean;
    created_at: string;
}

export interface PrivacyRequest {
    id: number;
    site_id: number;
    email: string;
    request_type: string;
    status: string;
    download_url?: string;
    workflow_run_id?: string | null;
    created_at: string;
    completed_at?: string | null;
}

export interface Paginator<T> {
    current_page: number;
    data: T[];
    first_page_url: string;
    from: number | null;
    last_page: number;
    last_page_url: string;
    next_page_url: string | null;
    path: string;
    per_page: number;
    prev_page_url: string | null;
    to: number | null;
    total: number;
}
