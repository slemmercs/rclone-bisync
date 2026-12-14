package services

import (
	"regexp"
	"strings"

	"github.com/slemmercs/rclone-bisync/internal/models"
)

var (
	validRemoteNameRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

	// PopularProviders highlights high-frequency cloud backends in the UI wizard and MCP.
	PopularProviders = map[string]bool{
		"drive": true, "onedrive": true, "dropbox": true, "box": true, "s3": true,
		"b2": true, "azureblob": true, "gcs": true, "sftp": true, "webdav": true, "smb": true, "alias": true,
	}
)

// CategorizeProvider returns the standardized category for a given Rclone backend type.
func CategorizeProvider(pType string) models.ProviderCategory {
	switch strings.ToLower(strings.TrimSpace(pType)) {
	case "drive", "onedrive", "dropbox", "box", "pcloud", "mega", "zoho", "yandex",
		"mailru", "hidrive", "opendrive", "sugasync", "uptobox", "pikpak", "seafile", "jottacloud", "koofr", "fichier":
		return models.CategoryCloud
	case "s3", "b2", "azureblob", "gcs", "google cloud storage", "swift", "storj",
		"wasabi", "minio", "digitalocean", "oracle", "cos", "sia", "filebase", "qingstor":
		return models.CategoryObject
	case "sftp", "ftp", "webdav", "smb", "http", "hdfs":
		return models.CategoryProtocol
	case "alias", "chunker", "crypt", "hasher", "union", "combine", "compress":
		return models.CategoryVirtual
	default:
		return models.CategoryOther
	}
}

func isBucketBased(pType string) bool {
	switch strings.ToLower(strings.TrimSpace(pType)) {
	case "s3", "b2", "gcs", "azureblob", "swift":
		return true
	}
	return false
}

func isBisyncIncompatible(pType string) bool {
	switch strings.ToLower(strings.TrimSpace(pType)) {
	case "union", "combine":
		return true
	}
	return false
}
