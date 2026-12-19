package context

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/celer-pkg/celer/internal/dirs"
)

type ExprVars struct {
	vars map[string]string
}

func (e ExprVars) Clone() ExprVars {
	cloned := ExprVars{vars: make(map[string]string, len(e.vars))}
	maps.Copy(cloned.vars, e.vars)
	return cloned
}

// Merge copies all variables from src, overwriting existing keys.
func (e *ExprVars) Merge(src ExprVars) {
	if e.vars == nil {
		e.vars = make(map[string]string, len(src.vars))
	}
	maps.Copy(e.vars, src.vars)
}

// Init initialize Variables with values from the context.
func (e *ExprVars) Init(ctx Context) {
	if e.vars == nil {
		e.vars = make(map[string]string)
	}

	e.vars["WORKSPACE_DIR"] = dirs.WorkspaceDir
	e.vars["BUILDTREES_DIR"] = dirs.BuildtreesDir
	e.vars["INSTALLED_DIR"] = "${INSTALLED_DIR}"
	e.vars["INSTALLED_DEV_DIR"] = "${INSTALLED_DEV_DIR}"
	e.vars["CMAKE_TOOLCHAIN_FILE"] = filepath.Join(dirs.WorkspaceDir, "toolchain_file.cmake")
	e.vars["CMAKE_BUILD_TYPE"] = ctx.BuildType()
	e.vars["CMAKE_BUILD_PARALLEL_LEVEL"] = strconv.Itoa(ctx.Jobs())
}

// Put stores or updates an expression variable.
func (e *ExprVars) Put(key, value string) {
	if e.vars == nil {
		e.vars = make(map[string]string)
	}

	if value != "" {
		e.vars[key] = value
	}
}

// Delete removes an expression variable.
func (e *ExprVars) Delete(key string) {
	delete(e.vars, key)
}

// Expand replace express with values.
func (e ExprVars) Expand(content string) string {
	if e.vars == nil {
		e.vars = make(map[string]string)
	}

	// A value may contain another var, loop until the text stops changing.
	for i := 0; i < len(e.vars)+1; i++ {
		prev := content
		for key, value := range e.vars {
			content = strings.ReplaceAll(content, fmt.Sprintf("${%s}", key), value)
			content = strings.ReplaceAll(content, fmt.Sprintf("$%s", key), value)
		}
		content = e.replaceEnvVars(content)
		if content == prev {
			break
		}
	}

	return content
}

// Lookup return value if found with key.
func (e *ExprVars) Lookup(key string) (string, bool) {
	if e.vars == nil {
		e.vars = make(map[string]string)
	}

	value, ok := e.vars[key]
	if !ok {
		return "", false
	}
	return value, true
}

// replaceEnvVars replace env express with env value.
func (e ExprVars) replaceEnvVars(content string) string {
	content = strings.ReplaceAll(content, "~", os.Getenv("HOME"))

	reg := regexp.MustCompile(`\$ENV\{([^}]+)\}`)
	return reg.ReplaceAllStringFunc(content, func(match string) string {
		varName := reg.FindStringSubmatch(match)[1]
		if value, ok := os.LookupEnv(varName); ok {
			return value
		}
		return match
	})
}
