package jobs

var All = []any{
	ProcessMediaAttachment{},
	DispatchPluginEvent{},
	DeliverWebhook{},
	ImportWXR{},
	PurgeTrashedPosts{},
	PurgePrivacyExports{},
	PublishDuePosts{},
}
