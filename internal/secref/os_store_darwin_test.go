//go:build darwin

package secref

import "testing"

func TestDarwinKeychainFindCopiesBeforeFree(t *testing.T) {
	const secret = "a\x00b"
	buf := []byte(secret)
	frees := 0
	store := darwinKeychainStore{
		findGenericPassword: func(_ uintptr, _ uint32, _ *byte, _ uint32, _ *byte, length *uint32, data **byte, item *uintptr) int32 {
			*length, *data, *item = uint32(len(buf)), &buf[0], 42
			return errSecSuccess
		},
		freeContent: func(_ uintptr, data *byte) int32 {
			if data != &buf[0] {
				t.Fatal("freed a different buffer")
			}
			frees++
			clear(buf)
			return errSecSuccess
		},
	}
	got, item, status := store.find("test")
	if status != errSecSuccess || item != 42 || frees != 1 || string(got) != secret {
		t.Fatalf("find returned status %d, item %d, %d frees, value %q", status, item, frees, got)
	}
}
