// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import "github.com/gsoultan/hermod/internal/notification"

// Notifier is the notification service the registry's own alerts go
// through, for alerts that are not about one workflow (the change capture
// watcher's). Sharing it shares the channels and the dedupe window.
func (r *Registry) Notifier() *notification.Service {
	return r.notificationService
}
