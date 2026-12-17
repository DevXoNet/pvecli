// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package guest

import "testing"

func TestGuestUIDPrefersStatusThenMeta(t *testing.T) {
	configData := map[string]interface{}{
		"meta":     "ctime=1,uid=from-meta,rtime=2",
		"hostname": "pvecli-qa-ct",
	}
	statusData := map[string]interface{}{"uid": "from-status"}

	if got := guestUID(configData, statusData); got != "from-status" {
		t.Fatalf("status uid = %q", got)
	}
	if got := guestUID(configData, map[string]interface{}{}); got != "from-meta" {
		t.Fatalf("meta uid = %q", got)
	}
	if got := guestName(configData); got != "pvecli-qa-ct" {
		t.Fatalf("hostname = %q", got)
	}
	if got := guestName(map[string]interface{}{"name": "pvecli-qa"}); got != "pvecli-qa" {
		t.Fatalf("name = %q", got)
	}
}
