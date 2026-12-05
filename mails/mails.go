package mails

import (
	"fmt"

	"go.laravel.com/mail"
)

// CommentNotification notifies a post author or site moderator about a new comment.
type CommentNotification struct {
	SiteName    string
	PostTitle   string
	AuthorName  string
	AuthorEmail string
	Status      string
	Excerpt     string
	ModerateURL string
}

func (m CommentNotification) Build() mail.Message {
	return mail.Message{
		Subject: fmt.Sprintf("[%s] New comment on %q", m.SiteName, m.PostTitle),
		View:    "mails.comment-notification",
		Data:    m,
	}
}

// UserInvitation welcomes a newly invited author/editor to a GoPress site.
type UserInvitation struct {
	SiteName string
	Name     string
	Role     string
	LoginURL string
}

func (m UserInvitation) Build() mail.Message {
	return mail.Message{
		Subject: fmt.Sprintf("You've been invited to %s", m.SiteName),
		View:    "mails.user-invitation",
		Data:    m,
	}
}

// PrivacyExportReady notifies a user when their GDPR personal data export or erasure completes.
type PrivacyExportReady struct {
	SiteName    string
	RequestType string // "export" or "erase"
	DownloadURL string
}

func (m PrivacyExportReady) Build() mail.Message {
	subject := fmt.Sprintf("[%s] Your personal data export is ready", m.SiteName)
	if m.RequestType == "erase" {
		subject = fmt.Sprintf("[%s] Your personal data erasure request is complete", m.SiteName)
	}
	return mail.Message{
		Subject: subject,
		View:    "mails.privacy-export-ready",
		Data:    m,
	}
}
