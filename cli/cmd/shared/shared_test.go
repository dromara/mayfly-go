package shared

import (
	"bufio"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestReadLine(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		want   string
		wantOk bool
	}{
		{"normal input", "hello\n", "hello", true},
		{"with spaces", "  hello world  \n", "hello world", true},
		{"empty line", "\n", "", true},
		{"no newline", "hello", "hello", true},
		{"empty input", "", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := bufio.NewReader(strings.NewReader(tt.input))
			got, ok := ReadLine(reader)
			if got != tt.want {
				t.Errorf("ReadLine() = %q, want %q", got, tt.want)
			}
			if ok != tt.wantOk {
				t.Errorf("ReadLine() ok = %v, want %v", ok, tt.wantOk)
			}
		})
	}
}

func TestFormatAddress(t *testing.T) {
	tests := []struct {
		name string
		host interface{}
		port interface{}
		want string
	}{
		{"normal", "localhost", 8080, "localhost:8080"},
		{"nil host", nil, 3306, ":3306"},
		{"ip address", "192.168.1.1", 22, "192.168.1.1:22"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatAddress(tt.host, tt.port)
			if got != tt.want {
				t.Errorf("FormatAddress() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseCodes(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"empty", "", nil},
		{"single", "mc-1", []string{"mc-1"}},
		{"multiple", "mc-1,mc-2", []string{"mc-1", "mc-2"}},
		{"spaces and empties", " mc-1 , , mc-2 ,", []string{"mc-1", "mc-2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseCodes(tt.in)
			if len(got) != len(tt.want) {
				t.Fatalf("ParseCodes(%q) = %v, want %v", tt.in, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("ParseCodes(%q)[%d] = %q, want %q", tt.in, i, got[i], tt.want[i])
				}
			}
		})
	}
}

func newCodeTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "test"}
	AddResourceCodeFlags(cmd, "machine", "machine code")
	AddResourceCodesFlags(cmd, "machine codes")
	return cmd
}

func TestGetCodeFromFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"code flag", []string{"--code", "mc-1"}, "mc-1"},
		{"hidden id alias is read as code", []string{"--id", "mc-legacy"}, "mc-legacy"},
		{"blank code falls through", []string{"--code", "   "}, ""},
		{"blank id alias falls through", []string{"--id", "   "}, ""},
		{"none", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := newCodeTestCmd()
			if err := cmd.ParseFlags(tt.args); err != nil {
				t.Fatalf("ParseFlags: %v", err)
			}
			got, err := GetCodeFromFlags(cmd, "machine")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("GetCodeFromFlags() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGetCodesFromFlags(t *testing.T) {
	t.Run("codes", func(t *testing.T) {
		cmd := newCodeTestCmd()
		if err := cmd.ParseFlags([]string{"--codes", "mc-1, mc-2"}); err != nil {
			t.Fatal(err)
		}
		got := GetCodesFromFlags(cmd)
		if len(got) != 2 || got[0] != "mc-1" || got[1] != "mc-2" {
			t.Fatalf("GetCodesFromFlags() = %v", got)
		}
	})
	t.Run("hidden ids alias is read as codes", func(t *testing.T) {
		cmd := newCodeTestCmd()
		if err := cmd.ParseFlags([]string{"--ids", "mc-1,mc-2"}); err != nil {
			t.Fatal(err)
		}
		got := GetCodesFromFlags(cmd)
		if len(got) != 2 || got[0] != "mc-1" || got[1] != "mc-2" {
			t.Fatalf("GetCodesFromFlags() = %v", got)
		}
	})
	t.Run("none", func(t *testing.T) {
		cmd := newCodeTestCmd()
		if got := GetCodesFromFlags(cmd); got != nil {
			t.Fatalf("GetCodesFromFlags() = %v, want nil", got)
		}
	})
}

func TestHasResourceCodeFlag(t *testing.T) {
	cmd := newCodeTestCmd()
	if HasResourceCodeFlag(cmd) {
		t.Fatal("expected false before flags parsed")
	}
	if err := cmd.ParseFlags([]string{"--code", "mc-1"}); err != nil {
		t.Fatal(err)
	}
	if !HasResourceCodeFlag(cmd) {
		t.Fatal("expected true when --code is given")
	}

	aliasCmd := newCodeTestCmd()
	if err := aliasCmd.ParseFlags([]string{"--id", "mc-legacy"}); err != nil {
		t.Fatal(err)
	}
	if !HasResourceCodeFlag(aliasCmd) {
		t.Fatal("expected true when hidden --id alias is given")
	}
}

func TestResourceCodeCompatAliasesAreHiddenAndRequired(t *testing.T) {
	hiddenCmd := newCodeTestCmd()
	for _, name := range []string{"id", "ids"} {
		f := hiddenCmd.Flags().Lookup(name)
		if f == nil || !f.Hidden {
			t.Fatalf("compat alias --%s must exist and be hidden: %+v", name, f)
		}
	}

	newRequiredCmd := func() *cobra.Command {
		cmd := &cobra.Command{
			Use:           "required-test",
			SilenceUsage:  true,
			SilenceErrors: true,
			RunE: func(c *cobra.Command, _ []string) error {
				_, err := GetCodeFromFlags(c, "machine")
				return err
			},
		}
		AddResourceCodeFlags(cmd, "machine", "machine code")
		MarkResourceCodeRequired(cmd)
		return cmd
	}

	cmd := newRequiredCmd()
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error when neither --code nor --id is provided")
	}
	for _, args := range [][]string{{"--code", "mc_1"}, {"--id", "mc_2"}} {
		cmd := newRequiredCmd()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute(%v): %v", args, err)
		}
	}
}
