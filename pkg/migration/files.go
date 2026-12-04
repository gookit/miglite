package migration

import (
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gookit/goutil/fsutil"
	"github.com/gookit/goutil/x/ccolor"
)

// CreateMigrations creates multi migration file with the specified names
func CreateMigrations(migrationsDir string, names []string) ([]string, error) {
	var files []string
	for _, name := range names {
		if name == "" || name[0] == '-' {
			return nil, fmt.Errorf("invalid migration name: %s", name)
		}

		filePath, err := CreateMigration(migrationsDir, name)
		if err != nil {
			return nil, err
		}
		files = append(files, filePath)
	}
	return files, nil
}

// CreateMigration creates a new migration file with the specified name
func CreateMigration(migrationsDir, name string) (string, error) {
	// Generate filename with current timestamp. format: YYYYMMDD-HHMMSS
	timestamp := time.Now().Format(DateLayout)
	filename := fmt.Sprintf("%s-%s.sql", timestamp, name)

	// Full path for the new migration file
	filePath := filepath.Join(migrationsDir, filename)
	if fsutil.IsFile(filePath) {
		return "", fmt.Errorf("migration file already exists: %s", filePath)
	}

	var userLine string
	u, err := user.Current()
	if err == nil {
		userLine = fmt.Sprintf("\n-- author: %s", filepath.Base(u.Username))
	}

	// Create the migration template
	content := fmt.Sprintf(`--
-- name: %s%s
-- created_at: %s
--

%s
-- Add your migration SQL here 👇

%s
-- Add your rollback SQL here (optional 👇)
`, name, userLine, timestamp, MarkUp, MarkDown)

	// Ensure the migrations directory exists
	if err = os.MkdirAll(migrationsDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create migrations directory: %v", err)
	}

	// Write the content to the file
	if err = os.WriteFile(filePath, []byte(content), 0644); err != nil {
		return "", fmt.Errorf("failed to write migration file: %v", err)
	}

	return filePath, nil
}

// FindMigrations finds all migration files in the specified directory, and returns them sorted by filename prefix
//
//   - migrationsDir: allow multiple directories separated by comma
func FindMigrations(migrationsDir string, recursive bool) ([]*Migration, error) {
	var migrations []*Migration
	ccolor.Printf("🔎  Discovering migrations from <green>%s</>\n", migrationsDir)

	dirPaths := strings.Split(migrationsDir, ",")
	for _, dirPath := range dirPaths {
		migList, err := findMigrations(dirPath, recursive)
		if err != nil {
			return nil, err
		}
		migrations = append(migrations, migList...)
	}

	// Sort migrations by timestamp
	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].IsBefore(migrations[j])
	})

	return migrations, nil
}
func findMigrations(dirPath string, recursive bool) ([]*Migration, error) {
	var migrations []*Migration

	// 禁用递归：只查找当前目录的sql文件
	if !recursive {
		err := fsutil.FindInDir(dirPath, func(path string, d fs.DirEntry) error {
			if d.IsDir() {
				return nil
			}

			// Only process .sql files
			fName := d.Name()
			if fName[0] != '_' && strings.HasSuffix(fName, ".sql") {
				migration, err := NewMigration(path)
				if err != nil {
					return err
				}
				migrations = append(migrations, migration)
			}
			return nil
		})
		return migrations, err
	}

	// filepath.Walk/WalkDir 会递归的遍历子目录
	err := filepath.WalkDir(dirPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		// 忽略掉 _ 开头的目录/文件 eg: _backup/xx.sql
		// NOTE: 只判断名字，不能判断整个路径，否则父级目录带 _ 前缀时会漏掉全部文件
		if path != dirPath && strings.HasPrefix(filepath.Base(path), "_") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			return nil
		}

		// Only process .sql files
		fName := d.Name()
		if fName[0] != '_' && strings.HasSuffix(fName, ".sql") {
			migration, err := NewMigration(path)
			if err != nil {
				return err
			}
			migrations = append(migrations, migration)
		}
		return nil
	})
	return migrations, err
}

// defines the regex pattern for extracting the date prefix from a filename
//
// format: YYYYMMDD-NNNNNN-{name}.sql
var regexFilename = regexp.MustCompile(`^(\d{8})-(\d{6})([\w-]+)\.sql$`)

// FilenameInfo represents the information extracted from a migration filename
//
//	eg: 20251105-102430-add-age-index.sql
//	=> {Time: time.Time{}, Date: "20251105-102430", Name: "add-age-index"}
type FilenameInfo struct {
	Time time.Time // parsed time from Date field
	Date string    // eg: 20251105-102430
	Name string    // eg: add-age-index
}

// parseFilename extracts the time,name from a migration filename
func parseFilename(filename string) (*FilenameInfo, error) {
	matches := regexFilename.FindStringSubmatch(filename)
	if len(matches) < 3 {
		return nil, fmt.Errorf("invalid filename format: %s, expected %s-{name}.sql", filename, PrefixFormat)
	}

	dateStr := matches[1] + "-" + matches[2]
	createTime, err := time.Parse(DateLayout, dateStr)
	if err != nil {
		createTime, err = time.Parse(DayLayout, matches[1])
		if err != nil {
			return nil, fmt.Errorf("invalid date in filename: %s", filename)
		}
	}

	return &FilenameInfo{
		Time: createTime,
		Date: dateStr,
		Name: strings.TrimLeft(matches[3], "-_"),
	}, nil
}
