// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package api

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/gsoultan/hermod/internal/advisor/cdcwatch"
	"github.com/gsoultan/hermod/internal/notification"
	"github.com/gsoultan/hermod/internal/storage"
)

// errNoRegistry is what a check reports in a server built without an
// engine registry, which is what resolves a source's secrets.
var errNoRegistry = errors.New("no engine registry to resolve the source's connection")

// startCDCWatch builds the change capture watcher and runs it until Stop.
// It reads the handler's storage each time, because first-time setup and a
// database switch replace it while the server runs.
func (s *Server) startCDCWatch() {
	s.cdcWatch = cdcwatch.NewWatcher(cdcwatch.Deps{
		Store:   s.cdcWatchStore,
		Locate:  s.locateSource,
		Alert:   s.cdcAlert,
		BaseURL: s.alertBaseURL,
	})
	ctx, stop := context.WithCancel(context.Background())
	s.stopCDCWatch = stop
	go s.cdcWatch.Run(ctx)
}

// cdcWatchStore returns nil, not a nil Storage in an interface, before setup.
func (s *Server) cdcWatchStore() cdcwatch.Store {
	st := s.currentStorage()
	if st == nil {
		return nil
	}
	return st
}

func (s *Server) locateSource(ctx context.Context, src storage.Source) (string, string, error) {
	reg := s.Handler.Registry
	if reg == nil {
		return "", "", errNoRegistry
	}
	connStr, driver, err := reg.SourceConnString(ctx, src)
	return driver, connStr, err
}

// cdcAlert sends through the registry's own notification service, so the
// channels and the dedupe window are the ones workflow alerts use. The
// alert is about a database, so it names no workflow.
func (s *Server) cdcAlert(ctx context.Context, level, title, message string) {
	reg := s.Handler.Registry
	if reg == nil || reg.Notifier() == nil {
		return
	}
	reg.Notifier().NotifyLevel(ctx, level, title, message, storage.Workflow{})
}

// alertBaseURL is the UI address set in the notification settings, for
// links in an alert; "" when none is set.
func (s *Server) alertBaseURL(ctx context.Context) string {
	st := s.currentStorage()
	if st == nil {
		return ""
	}
	raw, err := st.GetSetting(ctx, "notification_settings")
	if err != nil || raw == "" {
		return ""
	}
	var ns notification.NotificationSettings
	if json.Unmarshal([]byte(raw), &ns) != nil {
		return ""
	}
	return ns.BaseURL
}
