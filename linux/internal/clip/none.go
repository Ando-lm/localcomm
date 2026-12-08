package clip

import "context"

// nullProvider is used when the clipboard is disabled (headless daemons and
// protocol tests). It never reports changes and accepts writes silently.
type nullProvider struct{}

func (nullProvider) Name() string { return "none" }

func (nullProvider) Start(context.Context, func(Clip)) error { return nil }

func (nullProvider) Set(context.Context, Clip) error { return nil }

func (nullProvider) Close() error { return nil }
