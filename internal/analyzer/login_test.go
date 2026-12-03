package analyzer

import (
	"context"
	"testing"
)

func TestAnalyzeLoginForm(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{
			name:  "password form",
			input: `<form><input type="password"></form>`,
			want:  true,
		},
		{
			name: "nested field",
			input: `<form><div><label>Password` +
				`<input type="password">` +
				`</label></div></form>`,
			want: true,
		},
		{
			name:  "case insensitive",
			input: `<FORM><INPUT TYPE="PASSWORD"></FORM>`,
			want:  true,
		},
		{
			name: "second form",
			input: `<form><input type="search"></form>` +
				`<form><input type="password"></form>`,
			want: true,
		},
		{
			name: "registration also matches",
			input: `<form action="/register">` +
				`<input type="password"></form>`,
			want: true,
		},
		{
			name: "hidden disabled field",
			input: `<form hidden>` +
				`<input type="password" disabled></form>`,
			want: true,
		},
		{
			name:  "imperfect markup",
			input: `<form><div><input type=password>`,
			want:  true,
		},
		{
			name:  "empty page",
			input: "",
			want:  false,
		},
		{
			name:  "empty form",
			input: `<form></form>`,
			want:  false,
		},
		{
			name: "text form",
			input: `<form>` +
				`<input type="text" name="password"></form>`,
			want: false,
		},
		{
			name: "missing type",
			input: `<form>` +
				`<input autocomplete="current-password"></form>`,
			want: false,
		},
		{
			name:  "outside form",
			input: `<input type="password">`,
			want:  false,
		},
		{
			name: "after closed form",
			input: `<form></form>` +
				`<input type="password">`,
			want: false,
		},
		{
			name: "external form association",
			input: `<form id="login"></form>` +
				`<input type="password" form="login">`,
			want: false,
		},
		{
			name: "comment",
			input: `<!-- ` +
				`<form><input type="password"></form>` +
				` -->`,
			want: false,
		},
		{
			name: "script text",
			input: `<script>` +
				`const html = '<form><input type="password"></form>';` +
				`</script>`,
			want: false,
		},
		{
			name: "invalid type whitespace",
			input: `<form>` +
				`<input type=" password "></form>`,
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Analyze(
				context.Background(),
				[]byte(tt.input),
				"https://example.com/",
			)
			if err != nil {
				t.Fatal(err)
			}

			if got.HasLoginForm != tt.want {
				t.Fatalf(
					"HasLoginForm=%v, want %v",
					got.HasLoginForm,
					tt.want,
				)
			}
		})
	}
}
