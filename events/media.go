package events

// AttachmentStored is dispatched after a file is added to the media library.
type AttachmentStored struct {
	SiteID       int64 `json:"site_id"`
	AttachmentID int64 `json:"attachment_id"`
}
