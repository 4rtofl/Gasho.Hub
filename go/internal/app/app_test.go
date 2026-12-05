package app

import (
	"context"
	"path/filepath"
	"testing"

	"go.laravel.com/db"
)

// The database is the one given, whatever the shell says of Laravel Go's settings, and the application's folder is
// the database's, not the working directory's. Laravel Go's other settings in the shell, even ones it cannot take, stop
// nothing: gasho-hub hands it none of them.
func TestTheDatabaseIsTheOneGiven(t *testing.T) {
	// SQLite names the file by its real path: macOS's temporary folders are under a link (/var → /private/var).
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", "sqlite:"+filepath.Join(dir, "other.db"))
	t.Setenv("DB_CONNECTION", "other")
	t.Setenv("DB_WRITE_URL", "sqlite:"+filepath.Join(dir, "other-write.db"))
	t.Setenv("LOG_LEVEL", "nonsense")
	t.Setenv("APP_DEBUG", "yes-please")
	t.Setenv("APP_BASE_PATH", filepath.Join(dir, "elsewhere"))
	file := filepath.Join(dir, "sub", "hub.db")
	a, err := New(file)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if got := a.Config().App.BasePath; got != filepath.Join(dir, "sub") {
		t.Errorf("base path %s", got)
	}
	ctx := a.Context(context.Background())
	if _, err := Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	files, err := db.Select[string](ctx, "SELECT file FROM pragma_database_list WHERE name = 'main'")
	if err != nil || len(files) != 1 || files[0] != file {
		t.Fatalf("the database is %v (%v), want %s", files, err, file)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "other*")); len(matches) > 0 {
		t.Fatalf("made %v", matches)
	}
}
