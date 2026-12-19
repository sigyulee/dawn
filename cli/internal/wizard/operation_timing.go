package wizard

import "context"

func beforePathCheck(ctx context.Context) bool {
	return ctx.Err() == nil
}

func beforeDirectoryCreation(ctx context.Context) error {
	return ctx.Err()
}
