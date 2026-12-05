package secref

import "testing"

func TestDarwinKeychainFindCopiesBeforeFree(t *testing.T) {
	buffer := []byte{'a', 0, 'b'}
	freed := 0
	store := darwinKeychainStore{
		findGenericPassword: func(_ uintptr, _ uint32, _ *byte, _ uint32, _ *byte, length *uint32, data **byte, item *uintptr) int32 {
			*length, *data, *item = uint32(len(buffer)), &buffer[0], 42
			return errSecSuccess
		},
		freeContent: func(_ uintptr, data *byte) int32 {
			if data != &buffer[0] {
				t.Fatal("released a different buffer")
			}
			freed++
			clear(buffer)
			return errSecSuccess
		},
	}
	value, item, status := store.find("test-account")
	if string(value) != "a\x00b" || item != 42 || status != errSecSuccess || freed != 1 {
		t.Fatalf("find returned %q, item %d, status %d; released buffer %d times", value, item, status, freed)
	}
}
