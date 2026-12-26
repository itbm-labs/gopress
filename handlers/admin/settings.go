package admin

import (
	"bytes"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"go.laravel.com/workflow"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/internal/media"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/internal/wxr"
	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
	"github.com/itbm-labs/gopress/workflows"
)

// privacyRequestView is a privacy request with a link to its archive, if it has one.
type privacyRequestView struct {
	models.PrivacyRequest
	DownloadURL string `json:"download_url,omitempty"`
}

func SettingsShow(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageSiteOptions()); err != nil {
		return web.Fail(err)
	}
	site := multisite.Current(r)
	pages, _ := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "page").WhereEq("status", models.PostStatusPublish).OrderBy("title").Get(r)
	webhooks, _ := model.Query[models.Webhook]().WhereEq("site_id", site.ID).OrderByDesc("id").Get(r)
	privacyReqs, _ := model.Query[models.PrivacyRequest]().WhereEq("site_id", site.ID).OrderByDesc("id").Limit(20).Get(r)

	privacyViews := make([]privacyRequestView, 0, len(privacyReqs))
	for _, req := range privacyReqs {
		view := privacyRequestView{PrivacyRequest: req}
		if req.ArtifactPath != nil {
			view.DownloadURL, _ = urls.TemporarySignedRoute(r, "privacy.export", time.Hour, "request", req.ID)
		}
		privacyViews = append(privacyViews, view)
	}

	return inertia.Render("Admin/Settings/Index", inertia.Props{
		"site":            site,
		"pages":           pages,
		"webhooks":        webhooks,
		"privacyRequests": privacyViews,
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
		rule.Field(&f.Tagline, rule.Max(255)),
		rule.Field(&f.Locale, rule.Max(16)),
		rule.Field(&f.Timezone, rule.Max(64)),
		rule.Field(&f.PostsPerPage, rule.Between(1, 100)),
		rule.Field(&f.RobotsTxt, rule.Max(20000)),
		rule.Field(&f.SEOTitleSuffix, rule.Max(191)),
		rule.Field(&f.DefaultOGImage, rule.Max(2048)),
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

	// The current site can come from a cache, and SaveSiteSettings writes every column.
	site, err := model.Find[models.Site](r, multisite.Current(r).ID)
	if err != nil {
		return web.Fail(err)
	}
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

	if err := actions.SaveSiteSettings(r, &site); err != nil {
		return web.Fail(err)
	}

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
		rule.Field(&f.Secret, rule.Max(191)),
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
	if err := services.From(r).Outbound.CheckURL(form.URL); err != nil {
		return web.Invalid("url", "Enter a public http or https address. Webhooks cannot call internal network addresses.")
	}
	evts := form.Events
	if len(evts) == 0 {
		evts = []string{"post.published", "comment.created"}
	}
	site := multisite.Current(r)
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
	site := multisite.Current(r)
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
	site := multisite.Current(r)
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
	site := multisite.Current(r)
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
	site := multisite.Current(r)
	var uid *int64
	if u, err := model.Query[models.User]().WhereEq("email", form.Email).First(r); err == nil {
		// Accounts belong to the network, but an administrator manages only one site.
		member, err := actions.IsMember(r, site.ID, u.ID)
		if err != nil {
			return web.Fail(err)
		}
		if member || models.CurrentUser(r).IsSuperAdmin() {
			uid = &u.ID
		}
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
	if err != nil {
		return web.Fail(err)
	}
	// The workflow may already have changed the status, so update only this column.
	if err := model.Update(r, &reqRecord, db.Values{"workflow_run_id": string(runID)}); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Privacy request ("+form.RequestType+") started.")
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
	usage := make(map[int64]int64, len(sites))
	for _, site := range sites {
		if usage[site.ID], err = media.Usage(r, site.ID); err != nil {
			return web.Fail(err)
		}
	}
	return inertia.Render("Admin/Network/Index", inertia.Props{
		"sites":        sites,
		"storageBytes": usage,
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
		Path:               form.Path,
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
	if err := actions.CreateSite(r, &site); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Multisite tenant provisioned: "+site.Domain)
	return web.Redirect("/network/admin")
}

type UpdateSiteStatusForm struct {
	IsArchived     validation.Sometimes[bool]  `json:"is_archived"`
	StorageQuotaMB validation.Sometimes[int64] `json:"storage_quota_mb"`
}

func (f *UpdateSiteStatusForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.StorageQuotaMB, rule.Min(1)),
	)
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
	form, err := r.Validate[UpdateSiteStatusForm]()
	if err != nil {
		return web.Fail(err)
	}
	values := db.Values{}
	if archived, ok := form.IsArchived.Get(); ok {
		if archived && site.IsPrimary {
			return web.Invalid("is_archived", "The primary site cannot be archived.")
		}
		values["is_archived"] = archived
	}
	if quota, ok := form.StorageQuotaMB.Get(); ok {
		values["storage_quota_mb"] = quota
	}
	if len(values) > 0 {
		if err := model.Update(r, &site, values); err != nil {
			return web.Fail(err)
		}
	}
	_ = multisite.InvalidateSitesCache(r)
	inertia.Flash(r, "toast", "Site updated.")
	return web.Redirect("/network/admin")
}
