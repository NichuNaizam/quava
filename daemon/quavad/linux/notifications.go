//go:build linux

package linux

import (
	"context"

	"libquava/notifications"
)

// hostNotifications watches the session bus for the desktop's notifications.
type hostNotifications struct {
	watcher *notifications.DBusNotificationService
}

func (n hostNotifications) Start(ctx context.Context) error {
	return n.watcher.StartNotificationService(ctx)
}

func (n hostNotifications) Stop() error { return n.watcher.StopNotificationService() }

func (n hostNotifications) Dismiss(id uint32) error { return notifications.CloseNotification(id) }
