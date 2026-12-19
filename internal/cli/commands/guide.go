package commands

import (
	"os"

	"github.com/fluffyTighnari/levier/internal/ops/appproject"
)

// writeGuideIfMissing creates an initialization guide without overwriting an
// existing file. The project README.md is intentionally never used as the
// guide filename.
func writeGuideIfMissing(path, content string) (created bool, err error) {
	if _, err := os.Stat(path); err == nil {
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func ensureAppGuide(appName, credentials string) (string, error) {
	path := appproject.GuideFilename
	if _, err := writeGuideIfMissing(path, appproject.GuideFor(appName, projectRelativePath(credentials))); err != nil {
		return path, err
	}
	return path, nil
}
