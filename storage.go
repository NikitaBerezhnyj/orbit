package orbit

import "github.com/NikitaBerezhnyj/orbit/internal/storage"

// Storage keeps uploaded files by key. The default is the local disk under STORAGE_PATH.
type Storage = storage.Storage

// ErrFileNotFound is returned by Storage.Get and Storage.Delete for a key that does not exist.
var ErrFileNotFound = storage.ErrNotFound

// Storage replaces the file storage. Call it before the app starts.
func (a *App) Storage(s Storage) {
	a.storage = s
}
