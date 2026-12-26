package kiw

import (
	"strings"
	"testing"
)

func TestDynamicComponentDesugaring(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "static string literal",
			src:  `<component is="Badge" Variant="primary">Live</component>`,
			want: `{{component "Badge" (dict "Variant" "primary" "Body" "Live")}}`,
		},
		{
			name: "dynamic field expression self-closing",
			src:  `<component is={step.component} title={step.title} />`,
			want: `{{if .Step.Component}}{{component .Step.Component (dict "title" .Step.Title)}}{{end}}`,
		},
		{
			name: "dynamic component with fallback",
			src:  `<component is={step.component} fallback="EmptyState" title="Step" />`,
			want: `{{if .Step.Component}}{{component .Step.Component (dict "title" "Step")}}{{else}}{{component "EmptyState" (dict "title" "Step")}}{{end}}`,
		},
		{
			name: "dynamic component with props map",
			src:  `<component is={step.component} props={step.props} />`,
			want: `{{if .Step.Component}}{{component .Step.Component .Step.Props}}{{end}}`,
		},
		{
			name: "dynamic component with hydration directive",
			src:  `<component is={step.component} client:load props={step.props} />`,
			want: `{{if .Step.Component}}{{mount .Step.Component "load" .Step.Props}}{{end}}`,
		},
		{
			name: "Dynamic alias inside loop",
			src:  `<for s in={steps}><Dynamic is={s.component} label={s.title} /></for>`,
			want: `{{component $s.Component (dict "label" $s.Title)}}`,
		},
		{
			name: "ternary dynamic target",
			src:  `<component is={isDone ? 'Card' : 'Alert'} title="Status" />`,
			want: `{{if .IsDone}}{{component "Card" (dict "title" "Status")}}{{else}}{{component "Alert" (dict "title" "Status")}}{{end}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DesugarTemplate(tc.src)
			if err != nil {
				t.Fatalf("DesugarTemplate: %v", err)
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want substring %q", got, tc.want)
			}
		})
	}
}
