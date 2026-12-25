package ssg

import "testing"

func TestIsTIFF(t *testing.T) {
	if !isTIFF([]byte{'I', 'I', 42, 0, 1}) {
		t.Error("expected little-endian TIFF header to be detected")
	}
	if !isTIFF([]byte{'M', 'M', 0, 42, 1}) {
		t.Error("expected big-endian TIFF header to be detected")
	}
	if isTIFF([]byte{0x89, 'P', 'N', 'G'}) {
		t.Error("expected PNG header not to be detected as TIFF")
	}
}
