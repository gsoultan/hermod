// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/forms/options"
)

type FormHandler struct {
	*handlers.Handler
	previews *previewStore
	options  *options.Resolver
}

func NewFormHandler(h *handlers.Handler) *FormHandler {
	link := registryLink{h: h}
	return &FormHandler{Handler: h, previews: newPreviewStore(), options: options.NewResolver(link, link)}
}
