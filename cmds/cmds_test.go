package cmds

import (
	"reflect"
	"testing"

	"github.com/spf13/cobra"
)

func TestCompleteCommands(t *testing.T) {
	root := &cobra.Command{Use: "celer"}
	for _, name := range []string{"create", "deploy", "init", "install", "remove", "tree"} {
		root.AddCommand(&cobra.Command{
			Use: name,
			Run: func(*cobra.Command, []string) {},
		})
	}
	root.AddCommand(&cobra.Command{
		Use:    "secret",
		Hidden: true,
		Run:    func(*cobra.Command, []string) {},
	})

	all := []string{"create", "deploy", "init", "install", "remove", "tree"}
	tests := []struct {
		name       string
		toComplete string
		want       []string
	}{
		{name: "empty input", toComplete: "", want: all},
		{name: "unique prefix", toComplete: "de", want: []string{"deploy"}},
		{name: "shared prefix", toComplete: "in", want: []string{"init", "install"}},
		{name: "case insensitive", toComplete: "TR", want: []string{"tree"}},
		{name: "no match falls back to all", toComplete: "zzz", want: all},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, directive := completeCommands(root, nil, test.toComplete)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("completeCommandNames(%q) = %v, want %v", test.toComplete, got, test.want)
			}
			if directive != cobra.ShellCompDirectiveNoFileComp {
				t.Fatalf("directive = %v, want ShellCompDirectiveNoFileComp", directive)
			}
		})
	}
}
