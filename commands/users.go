package commands

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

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
	username := strings.ToLower(strings.TrimSpace(c.Args[0]))
	email := strings.ToLower(strings.TrimSpace(c.Args[1]))

	role := models.Role(cmd.role)
	validRoles := map[models.Role]bool{
		models.RoleSuperAdmin:    true,
		models.RoleAdministrator: true,
		models.RoleEditor:        true,
		models.RoleAuthor:        true,
		models.RoleContributor:   true,
		models.RoleSubscriber:    true,
	}
	if !validRoles[role] {
		return fmt.Errorf("invalid role %q", cmd.role)
	}

	displayName := strings.TrimSpace(cmd.name)
	if displayName == "" {
		displayName = username
	}

	plainPassword := cmd.password
	generated := false
	if plainPassword == "" {
		buf := make([]byte, 12)
		_, _ = rand.Read(buf)
		plainPassword = hex.EncodeToString(buf)
		generated = true
	}

	pwHash, err := hash.Make(ctx, plainPassword)
	if err != nil {
		return err
	}

	u := models.User{
		Name:         displayName,
		Username:     username,
		Email:        email,
		Password:     pwHash,
		Role:         role,
		Locale:       "en_US",
		Capabilities: db.JSON[[]string]{V: []string{}},
	}
	if err := model.Create(ctx, &u); err != nil {
		return err
	}

	if cmd.siteID > 0 {
		su := models.SiteUser{
			SiteID: cmd.siteID,
			UserID: u.ID,
			Role:   role,
		}
		_ = model.Create(ctx, &su)
	}

	c.Successf("Created user #%d %s <%s> with role %s.", u.ID, u.Username, u.Email, u.Role)
	if generated {
		c.Linef("Generated password: %s", plainPassword)
	}
	return nil
}
