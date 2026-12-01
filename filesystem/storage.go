package storage

// Disk is the filesystem storage contract (Local, Memory, S3, MinIO, R2, etc.).
type Disk interface {
	Put(path string, data []byte) error
	Get(path string) ([]byte, error)
	Exists(path string) bool
	Delete(path string) error
}
