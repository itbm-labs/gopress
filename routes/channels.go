package routes

import (
	"strconv"

	"go.laravel.com/broadcast"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/models"
)

func Channels(channel *routing.Channels) {
	// Collaborative post-locking presence channel (presence-post.{post}).
	channel.Presence("post.{post}", func(r *web.Request, user *models.User) (*broadcast.Member, error) {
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

	channel.Private("site.{site}.posts", func(_ *web.Request, user *models.User) (bool, error) {
		return user.Can(models.CapEditPosts), nil
	})

	channel.Private("site.{site}.comments", func(_ *web.Request, user *models.User) (bool, error) {
		return user.Can(models.CapModerateComments), nil
	})

	channel.Private("site.{site}.plugins", func(_ *web.Request, user *models.User) (bool, error) {
		return user.Can(models.CapActivatePlugins), nil
	})
}
