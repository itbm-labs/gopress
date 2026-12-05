package admin

import (
	"bytes"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"go.laravel.com/workflow"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/internal/wxr"
	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/workflows"
)

func SettingsShow(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageSiteOptions()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	pages, _ := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "page").WhereEq("status", models.PostStatusPublish).OrderBy("title").Get(r)
	webhooks, _ := model.Query[models.Webhook]().WhereEq("site_id", site.ID).OrderByDesc("id").Get(r)
	privacyReqs, _ := model.Query[models.PrivacyRequest]().WhereEq("site_id", site.ID).OrderByDesc("id").Limit(20).Get(r)

	return inertia.Render("Admin/Settings/Index", inertia.Props{
		"site":            site,
		"pages":           pages,
		"webhooks":        webhooks,
		"privacyRequests": privacyReqs,
	})
}

type UpdateSettingsForm struct {
	Name                string `json:"name"`
	Tagline             string `json:"tagline"`
	Locale              string `json:"locale"`
	Timezone            string `json:"timezone"`
	PermalinkStructure  string `json:"permalink_structure"`
	PostsPerPage        int    `json:"posts_per_page"`
	CommentsEnabled     bool   `json:"comments_enabled"`
	CommentModeration   bool   `json:"comment_moderation"`
	RegistrationEnabled bool   `json:"registration_enabled"`
	HomepageMode        string `json:"homepage_mode"`
	HomepagePostID      int64  `json:"homepage_post_id"`
	RobotsTxt           string `json:"robots_txt"`
	SEOTitleSuffix      string `json:"seo_title_suffix"`
	DefaultOGImage      string `json:"default_og_image"`
}

func (f *UpdateSettingsForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(191)),
		rule.Field(&f.PostsPerPage, rule.Between(1, 100)),
	)
}

func SettingsUpdate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageSiteOptions()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[UpdateSettingsForm]()
	if err != nil {
		return web.Fail(err)
	}

	site := activeSite(r)
	site.Name = form.Name
	site.Tagline = form.Tagline
	if form.Locale != "" {
		site.Locale = form.Locale
	}
	if form.Timezone != "" {
		site.Timezone = form.Timezone
	}
	if form.PermalinkStructure != "" {
		site.PermalinkStructure = form.PermalinkStructure
	}
	site.PostsPerPage = form.PostsPerPage
	site.CommentsEnabled = form.CommentsEnabled
	site.CommentModeration = form.CommentModeration
	site.RegistrationEnabled = form.RegistrationEnabled
	if form.HomepageMode != "" {
		site.Settings.V.HomepageMode = form.HomepageMode
	}
	site.Settings.V.HomepagePostID = form.HomepagePostID
	site.Settings.V.RobotsTxt = form.RobotsTxt
	site.Settings.V.SEOTitleSuffix = form.SEOTitleSuffix
	site.Settings.V.DefaultOGImage = form.DefaultOGImage

	if err := model.Save(r, &site); err != nil {
		return web.Fail(err)
	}
	_ = options.Set(r, site.ID, "blogname", site.Name, true)
	_ = options.Set(r, site.ID, "blogdescription", site.Tagline, true)
	_ = multisite.InvalidateSitesCache(r)
	_ = options.PurgePageCache(r, site.ID)

	inertia.Flash(r, "toast", "Settings saved.")
	return web.Redirect("/admin/settings")
}

type StoreWebhookForm struct {
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	Secret string   `json:"secret"`
	Events []string `json:"events"`
}

func (f *StoreWebhookForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.URL, rule.Required, rule.URL, rule.Max(512)),
	)
}

func WebhooksStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageSiteOptions()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[StoreWebhookForm]()
	if err != nil {
		return web.Fail(err)
	}
	evts := form.Events
	if len(evts) == 0 {
		evts = []string{"post.published", "comment.created"}
	}
	site := activeSite(r)
	wh := models.Webhook{
		SiteID: site.ID,
		Name:   form.Name,
		URL:    form.URL,
		Secret: form.Secret,
		Events: db.JSON[[]string]{V: evts},
		Active: true,
	}
	if err := model.Create(r, &wh); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "Webhook created.")
	return web.Redirect("/admin/settings")
}

func WebhooksDestroy(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageSiteOptions()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("webhook")
	if err != nil {
		return web.Fail(err)
	}
	wh, err := model.Query[models.Webhook]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &wh); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "Webhook deleted.")
	return web.Redirect("/admin/settings")
}

type ImportWXRForm struct {
	File *web.Upload `json:"file"`
}

func (f *ImportWXRForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.File, rule.Required, rule.Max(51200)),
	)
}

func ImportWXRStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.RequireCapability(models.CapImport)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[ImportWXRForm]()
	if err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	storedPath, err := form.File.Store(r, storage.Use("local"), "imports")
	if err != nil {
		return web.Fail(err)
	}
	_, err = queue.Dispatch(r, jobs.ImportWXR{
		SiteID:      site.ID,
		Disk:        "local",
		StoragePath: storedPath,
	})
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "WXR import queued.")
	return web.Redirect("/admin/settings")
}

func ExportWXRDownload(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.RequireCapability(models.CapExport)); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	doc, err := actions.ExportWXRDocument(r, site, r.Root())
	if err != nil {
		return web.Fail(err)
	}
	var buf bytes.Buffer
	if err := wxr.Export(&buf, doc); err != nil {
		return web.Fail(err)
	}
	return web.Text(buf.String()).
		WithHeader("Content-Type", "application/xml; charset=utf-8").
		WithHeader("Content-Disposition", `attachment; filename="gopress-export.xml"`)
}

type PrivacyRequestForm struct {
	Email       string `json:"email" transform:"lowercase"`
	RequestType string `json:"request_type"`
}

func (f *PrivacyRequestForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.RequestType, rule.Required, rule.In("export", "erase")),
	)
}

func PrivacyRequestStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageSiteOptions()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[PrivacyRequestForm]()
	if err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	var uid *int64
	if u, err := model.Query[models.User]().WhereEq("email", form.Email).First(r); err == nil {
		id := u.ID
		uid = &id
	}

	reqRecord := models.PrivacyRequest{
		SiteID:      site.ID,
		UserID:      uid,
		Email:       form.Email,
		RequestType: form.RequestType,
		Status:      "pending",
	}
	if err := model.Create(r, &reqRecord); err != nil {
		return web.Fail(err)
	}

	runID, err := workflow.Start(r, workflows.GDPRPrivacyWorkflow{
		SiteID:    site.ID,
		RequestID: reqRecord.ID,
	})
	if err == nil {
		s := string(runID)
		reqRecord.WorkflowRunID = &s
		_ = model.Save(r, &reqRecord)
	}

	inertia.Flash(r, "toast", "GDPR "+form.RequestType+" workflow started.")
	return web.Redirect("/admin/settings")
}

// NetworkIndex renders the Multisite Network Admin screen for Super Admins (/network/admin).
func NetworkIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageNetwork()); err != nil {
		return web.Fail(err)
	}
	sites, err := model.Query[models.Site]().OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Network/Index", inertia.Props{
		"sites": sites,
	})
}

type CreateSiteForm struct {
	Domain         string `json:"domain" transform:"lowercase"`
	Path           string `json:"path"`
	Name           string `json:"name"`
	Tagline        string `json:"tagline"`
	ActiveTheme    string `json:"active_theme"`
	StorageQuotaMB int64  `json:"storage_quota_mb"`
}

func (f *CreateSiteForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Domain, rule.Required, rule.Max(191)),
		rule.Field(&f.Name, rule.Required, rule.Max(191)),
	)
}

func NetworkSitesStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageNetwork()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[CreateSiteForm]()
	if err != nil {
		return web.Fail(err)
	}
	sitePath := strings.TrimSpace(form.Path)
	if sitePath == "" {
		sitePath = "/"
	}
	themeSlug := form.ActiveTheme
	if themeSlug == "" {
		themeSlug = "starter-folio"
	}
	quota := form.StorageQuotaMB
	if quota <= 0 {
		quota = 1024
	}

	site := models.Site{
		Domain:             form.Domain,
		Path:               sitePath,
		Name:               form.Name,
		Tagline:            form.Tagline,
		Locale:             "en",
		Timezone:           "UTC",
		ActiveTheme:        themeSlug,
		PermalinkStructure: "/%postname%/",
		PostsPerPage:       10,
		CommentsEnabled:    true,
		StorageQuotaMB:     quota,
		Settings:           db.JSON[models.SiteSettings]{V: models.SiteSettings{HomepageMode: "posts"}},
	}
	if err := model.Create(r, &site); err != nil {
		return web.Fail(err)
	}

	// Provision default category & post_tag taxonomies on the new site.
	_ = model.Create(r, &models.Taxonomy{SiteID: site.ID, Slug: "category", Label: "Categories", Hierarchical: true, Public: true, PostTypes: db.JSON[[]string]{V: []string{"post"}}, RewriteSlug: "category"})
	_ = model.Create(r, &models.Taxonomy{SiteID: site.ID, Slug: "post_tag", Label: "Tags", Hierarchical: false, Public: true, PostTypes: db.JSON[[]string]{V: []string{"post"}}, RewriteSlug: "tag"})

	_ = multisite.InvalidateSitesCache(r)
	inertia.Flash(r, "toast", "Multisite tenant provisioned: "+site.Domain)
	return web.Redirect("/network/admin")
}

type UpdateSiteStatusForm struct {
	IsArchived     bool  `json:"is_archived"`
	StorageQuotaMB int64 `json:"storage_quota_mb"`
}

func NetworkSitesUpdate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageNetwork()); err != nil {
		return web.Fail(err)
	}
	id, err := r.PathInt("site")
	if err != nil {
		return web.Fail(err)
	}
	site, err := model.Find[models.Site](r, id)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[UpdateSiteStatusForm]()
	if err != nil {
		return web.Fail(err)
	}
	site.IsArchived = form.IsArchived
	if form.StorageQuotaMB > 0 {
		site.StorageQuotaMB = form.StorageQuotaMB
	}
	if err := model.Save(r, &site); err != nil {
		return web.Fail(err)
	}
	_ = multisite.InvalidateSitesCache(r)
	inertia.Flash(r, "toast", "Site updated.")
	return web.Redirect("/network/admin")
}
