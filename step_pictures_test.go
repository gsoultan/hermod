// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package hermod

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

func TestStepPicturesKeepTheNewestWithinTheirLimits(t *testing.T) {
	plain := t.Context()
	AddStepPicture(plain, Picture{Label: "lost", Image: "x"})
	if KeepsStepPictures(plain) || StepPicturesFrom(plain) != nil {
		t.Fatal("a step nobody records kept a picture")
	}

	ctx := WithStepWait(context.Background())
	if !KeepsStepPictures(ctx) {
		t.Fatal("a recorded step keeps no pictures")
	}
	for i := range MaxStepPictures + 5 {
		AddStepPicture(ctx, Picture{Label: strconv.Itoa(i), Image: "x"})
	}
	got := StepPicturesFrom(ctx)
	if len(got) != MaxStepPictures || got[0].Label != "5" || got[len(got)-1].Label != strconv.Itoa(MaxStepPictures+4) {
		t.Fatalf("kept %d pictures, from %q to %q", len(got), got[0].Label, got[len(got)-1].Label)
	}

	// Two large ones leave no room for the small ones before them, and one too
	// large on its own does not push the others out.
	big := strings.Repeat("x", maxStepPictureBytes/2)
	AddStepPicture(ctx, Picture{Label: "a", Image: big})
	AddStepPicture(ctx, Picture{Label: "b", Image: big})
	AddStepPicture(ctx, Picture{Label: "huge", Image: big + big + "x"})
	got = StepPicturesFrom(ctx)
	if len(got) != 2 || got[0].Label != "a" || got[1].Label != "b" {
		t.Fatalf("kept %d pictures", len(got))
	}
	if StepWaitFrom(ctx) != nil {
		t.Error("a picture was recorded as a wait")
	}
}
