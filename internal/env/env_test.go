package env

import (
	"os"
	"strings"
	"testing"
)

func TestJoinPaths(t *testing.T) {
	sep := string(os.PathListSeparator)

	tests := []struct {
		name     string
		existing string
		paths    []string
		want     string
	}{
		{
			name:     "empty env",
			existing: "",
			paths:    []string{"/new/a", "/new/b"},
			want:     "/new/a" + sep + "/new/b",
		},
		{
			name:     "appends existing env paths",
			existing: "/old/a" + sep + "/old/b",
			paths:    []string{"/new/a"},
			want:     "/new/a" + sep + "/old/a" + sep + "/old/b",
		},
		{
			name:     "filters paths already in env",
			existing: "/old/a" + sep + "/old/b",
			paths:    []string{"/new/a", "/old/b", "/old/a"},
			want:     "/new/a" + sep + "/old/a" + sep + "/old/b",
		},
		{
			name:     "no paths to add",
			existing: "/old/a",
			paths:    []string{"/old/a"},
			want:     "/old/a",
		},
		{
			name:     "no paths and empty env",
			existing: "",
			paths:    nil,
			want:     "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			const key = "CELER_TEST_JOIN_PATHS"
			t.Setenv(key, test.existing)

			if got := JoinPaths(key, test.paths...); got != test.want {
				t.Fatalf("JoinPaths() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestJoinPaths_PanicsOnEmptyKey(t *testing.T) {
	for _, key := range []string{"", "   "} {
		t.Run(key, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("JoinPaths() did not panic")
				}
			}()
			JoinPaths(key, "/a")
		})
	}
}

func TestJoinPaths_DoesNotModifyExistingEnv(t *testing.T) {
	const key = "CELER_TEST_JOIN_PATHS_UNCHANGED"
	t.Setenv(key, "/old")

	got := JoinPaths(key, "/new")
	if !strings.HasPrefix(got, "/new") {
		t.Fatalf("JoinPaths() = %q, want new path first", got)
	}
	if env := os.Getenv(key); env != "/old" {
		t.Fatalf("env %s = %q, want /old", key, env)
	}
}

func TestJoinSpace(t *testing.T) {
	tests := []struct {
		name  string
		paths []string
		want  string
	}{
		{name: "joins paths", paths: []string{"/a", "/b", "/c"}, want: "/a /b /c"},
		{name: "skips empty and whitespace", paths: []string{"", "/a", "   ", "/b", "\t"}, want: "/a /b"},
		{name: "all blank", paths: []string{"", " ", "\n"}, want: ""},
		{name: "nil", paths: nil, want: ""},
		{name: "preserves surrounding spaces", paths: []string{" /a ", "/b"}, want: " /a  /b"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := JoinSpace(test.paths...); got != test.want {
				t.Fatalf("JoinSpace() = %q, want %q", got, test.want)
			}
		})
	}
}
