package admin

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/models"
)

func CommentsIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ModerateComments()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	var filters struct {
		Status string `json:"status"`
	}
	_ = r.QueryInto(&filters)

	q := model.Query[models.Comment]().
		WhereEq("site_id", site.ID).
		With("post", "user")

	if filters.Status != "" && filters.Status != "all" {
		q = q.WhereEq("status", filters.Status)
	} else {
		q = q.WhereNe("status", models.CommentStatusTrash)
	}

	comments, err := q.OrderByDesc("created_at").OrderByDesc("id").Paginate(r, r.Page(25))
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Comments/Index", inertia.Props{
		"comments": comments,
		"filters":  filters,
	})
}

type ModerateCommentForm struct {
	Status models.CommentStatus `json:"status"`
}

func (f *ModerateCommentForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Status, rule.Required, rule.In(
			models.CommentStatusApproved,
			models.CommentStatusPending,
			models.CommentStatusSpam,
			models.CommentStatusTrash,
		)),
	)
}

func CommentsUpdate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ModerateComments()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("comment")
	if err != nil {
		return web.Fail(err)
	}
	comment, err := model.Query[models.Comment]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[ModerateCommentForm]()
	if err != nil {
		return web.Fail(err)
	}

	comment.Status = form.Status
	if err := model.Save(r, &comment); err != nil {
		return web.Fail(err)
	}
	_ = actions.RefreshPostCommentCount(r, comment.PostID)
	_ = options.PurgePageCache(r, site.ID)

	inertia.Flash(r, "toast", "Comment status updated.")
	return web.Redirect("/admin/comments")
}

func CommentsDestroy(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ModerateComments()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("comment")
	if err != nil {
		return web.Fail(err)
	}
	comment, err := model.Query[models.Comment]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	postID := comment.PostID
	if err := model.Delete(r, &comment); err != nil {
		return web.Fail(err)
	}
	_ = actions.RefreshPostCommentCount(r, postID)
	_ = options.PurgePageCache(r, site.ID)

	inertia.Flash(r, "toast", "Comment deleted.")
	return web.Redirect("/admin/comments")
}
