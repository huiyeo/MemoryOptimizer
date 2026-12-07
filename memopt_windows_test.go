package main

import "testing"

func TestEnableTokenPrivilegeRejectsUnknownName(t *testing.T) {
	// 特权名不是合法的 UTF-16 字符串时，必须在名字解析处返回 false，而不是继续调用令牌 API。
	granted, status := enableTokenPrivilege("\x00\x00broken")
	if granted {
		t.Fatalf("granted = true, want false")
	}
	if status != errorInvalidName {
		t.Fatalf("status = %#x, want %#x", status, errorInvalidName)
	}
}

func TestSelectBestICOImageFromEmbeddedAsset(t *testing.T) {
	img, ok := selectBestICOImage(embeddedAppICO, 16)
	if !ok || len(img) == 0 {
		t.Fatalf("expected embedded app.ico to yield a valid 16x16 image")
	}
}
