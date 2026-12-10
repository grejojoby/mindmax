//go:build !darwin && !linux

package vault

func watchTree(_ string, _ manifest) folderEvents { return nil }
