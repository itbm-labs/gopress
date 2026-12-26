package commands

import (
	"context"
	"crypto/rand"
	"flag"
	"fmt"
	"net/mail"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/models"
)

// UserCreate creates a new GoPress user account with the specified WordPress role.
type UserCreate struct {
	name     string
	role     string
	password string
	siteID   int64
}

func (*UserCreate) Name() string        { return "user:create" }
func (*UserCreate) Description() string { return "Create a new GoPress user with a WordPress role" }

func (cmd *UserCreate) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.name, "name", "", "Display name (defaults to username)")
	flags.StringVar(&cmd.role, "role", string(models.RoleSubscriber), "Role: super_admin, administrator, editor, author, contributor, subscriber")
	flags.StringVar(&cmd.password, "password", "", "Account password (auto-generated if omitted)")
	flags.Int64Var(&cmd.siteID, "site", 0, "Optional site ID to assign per-site role membership")
}

func (*UserCreate) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "username", Description: "Unique login username", Required: true},
		{Name: "email", Description: "Unique email address", Required: true},
	}
}

func (cmd *UserCreate) Run(ctx context.Context, c *console.Console) error {
	role := models.Role(cmd.role)
	if !slices.Contains(models.AllRoles, role) {
		return fmt.Errorf("invalid role %q", cmd.role)
	}
	email := strings.TrimSpace(c.Args[1])
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		return fmt.Errorf("invalid email address %q", email)
	}
	if cmd.siteID > 0 {
		if _, err := model.Find[models.Site](ctx, cmd.siteID); err != nil {
			return fmt.Errorf("find site %d: %w", cmd.siteID, err)
		}
	}

	password, generated := passwordOrRandom(cmd.password)
	u, err := actions.CreateUser(ctx, actions.UserInput{
		Name:     cmd.name,
		Username: c.Args[0],
		Email:    email,
		Password: password,
		Role:     role,
	})
	if err != nil {
		return err
	}

	if cmd.siteID > 0 {
		su := models.SiteUser{
			SiteID: cmd.siteID,
			UserID: u.ID,
			Role:   role,
		}
		if err := model.Create(ctx, &su); err != nil {
			return fmt.Errorf("created user #%d, but not the site membership: %w", u.ID, err)
		}
	}

	c.Successf("Created user #%d %s <%s> with role %s.", u.ID, u.Username, u.Email, u.Role)
	if generated {
		c.Linef("Generated password: %s", password)
	}
	return nil
}

// UserPassword replaces the password of an account.
type UserPassword struct {
	password string
}

func (*UserPassword) Name() string        { return "user:password" }
func (*UserPassword) Description() string { return "Set a new password for a GoPress user" }

func (cmd *UserPassword) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.password, "password", "", "New password (auto-generated if omitted)")
}

func (*UserPassword) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "user", Description: "Username or email address", Required: true},
	}
}

func (cmd *UserPassword) Run(ctx context.Context, c *console.Console) error {
	login := strings.ToLower(strings.TrimSpace(c.Args[0]))
	column := "username"
	if strings.Contains(login, "@") {
		column = "email"
	}
	user, err := model.Query[models.User]().WhereEq(column, login).First(ctx)
	if err != nil {
		return fmt.Errorf("find user %q: %w", login, err)
	}
	password, generated := passwordOrRandom(cmd.password)
	if err := actions.SetPassword(ctx, &user, password); err != nil {
		return err
	}
	c.Successf("Changed the password of %s <%s>.", user.Username, user.Email)
	if generated {
		c.Linef("Generated password: %s", password)
	}
	return nil
}

func passwordOrRandom(chosen string) (password string, generated bool) {
	if chosen != "" {
		return chosen, false
	}
	return rand.Text(), true
}
