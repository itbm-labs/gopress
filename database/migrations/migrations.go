package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_application_passwords_table", Run: createApplicationPasswordsTable},
	{Name: "0001_01_01_000002_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000003_create_jobs_table", Run: createJobsTable},
	{Name: "0001_01_01_000004_create_workflow_tables", Run: createWorkflowTables},
	{Name: "2026_12_04_000001_create_sites_table", Run: createSitesTable},
	{Name: "2026_12_04_000002_create_site_users_table", Run: createSiteUsersTable},
	{Name: "2026_12_04_000003_create_posts_table", Run: createPostsTable},
	{Name: "2026_12_04_000004_create_post_revisions_table", Run: createPostRevisionsTable},
	{Name: "2026_12_04_000005_create_taxonomies_table", Run: createTaxonomiesTable},
	{Name: "2026_12_04_000006_create_terms_table", Run: createTermsTable},
	{Name: "2026_12_04_000007_create_term_relationships_table", Run: createTermRelationshipsTable},
	{Name: "2026_12_04_000008_create_comments_table", Run: createCommentsTable},
	{Name: "2026_12_04_000009_create_options_table", Run: createOptionsTable},
	{Name: "2026_12_04_000010_create_menus_table", Run: createMenusTable},
	{Name: "2026_12_04_000011_create_plugins_table", Run: createPluginsTable},
	{Name: "2026_12_04_000012_create_webhooks_table", Run: createWebhooksTable},
	{Name: "2026_12_04_000013_create_privacy_requests_table", Run: createPrivacyRequestsTable},
	{Name: "2026_12_27_000001_add_storage_bytes_to_posts", Run: addStorageBytesToPosts},
	{Name: "2026_12_27_000002_sanitize_stored_raw_html", Run: sanitizeStoredRawHTML},
	{Name: "2026_12_27_000003_move_roles_to_sites", Run: moveRolesToSites},
}
