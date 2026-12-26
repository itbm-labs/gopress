package routes

import (
	"strconv"

	"go.laravel.com/broadcast"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/models"
)

func Channels(channel *routing.Channels) {
	// Collaborative post-locking presence channel (presence-post.{post}).
	channel.Presence("post.{post}", func(r *web.Request, user *models.User) (*broadcast.Member, error) {
		id, err := r.PathInt("post")
		if err != nil {
			return nil, err
		}
		post, err := model.Find[models.Post](r, id)
		if err != nil {
			return nil, err
		}
		user = models.OnSite(r, user, post.SiteID)
		if !user.Can(models.CapEditPosts) {
			return nil, nil
		}
		return &broadcast.Member{
			ID: strconv.FormatInt(user.ID, 10),
			Info: map[string]any{
				"id":   user.ID,
				"name": user.Name,
				"role": user.Role,
			},
		}, nil
	})

	channel.Private("site.{site}.posts", canOnSite(models.CapEditPosts))
	channel.Private("site.{site}.comments", canOnSite(models.CapModerateComments))
	channel.Private("site.{site}.plugins", canOnSite(models.CapActivatePlugins))
}

// canOnSite permits people who have a capability on the site in the channel name.
func canOnSite(capability string) func(*web.Request, *models.User) (bool, error) {
	return func(r *web.Request, user *models.User) (bool, error) {
		siteID, err := r.PathInt("site")
		if err != nil {
			return false, err
		}
		return models.OnSite(r, user, siteID).Can(capability), nil
	}
}
