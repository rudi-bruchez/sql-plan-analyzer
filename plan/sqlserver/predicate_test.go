package sqlserver

import (
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
)

func TestFormatPredicate(t *testing.T) {
	cases := []struct {
		name, raw string
		aliases   map[string]string
		want      string
	}{
		{
			name:    "alias and AND on its own line",
			raw:     "[db].[dbo].[Orders].[CustomerID] as [o].[CustomerID]=[@p1] AND [o].[Status]=(1)",
			aliases: map[string]string{"[db].[dbo].[Orders]": "o"},
			want:    "o.CustomerID=@p1\n  AND o.Status=(1)",
		},
		{
			name: "CONVERT_IMPLICIT kept as is",
			raw:  "CONVERT_IMPLICIT(int,[x],0)",
			want: "CONVERT_IMPLICIT(int,x,0)",
		},
		{
			name:    "prefix shortened to the alias of the map",
			raw:     "[db].[dbo].[Orders].[Status]=(1)",
			aliases: map[string]string{"[db].[dbo].[Orders]": "o"},
			want:    "o.Status=(1)",
		},
		{
			name: "string literal untouched",
			raw:  "[t].[c]=N'[a] AND [b]'",
			want: "t.c=N'[a] AND [b]'",
		},
		{
			name: "name that needs its brackets keeps them",
			raw:  "[db].[dbo].[Order Details].[Unit Price]>(0)",
			want: "[Order Details].[Unit Price]>(0)",
		},
		{
			name: "nested OR indented one level deeper",
			raw:  "[a]=(1) AND ([b]=(2) OR [c]=(3))",
			want: "a=(1)\n  AND (b=(2)\n    OR c=(3))",
		},
		{
			name: "a column named Or keeps its brackets and its line",
			raw:  "[T].[Or]=(1) AND [T].[x]=(2)",
			want: "T.[Or]=(1)\n  AND T.x=(2)",
		},
		{
			name: "a column named Order keeps its brackets",
			raw:  "[db].[dbo].[T].[Order]>(0)",
			want: "T.[Order]>(0)",
		},
	}
	for _, c := range cases {
		if got := FormatPredicate(c.raw, c.aliases); got != c.want {
			t.Errorf("%s: FormatPredicate(%q) =\n%q\nwant\n%q", c.name, c.raw, got, c.want)
		}
	}

	// Read fills Formatted: issue1.sqlplan node 10, residual predicate
	// (measured raw: [DB].[dbo].[BASE_CONTACTS].[LIMBO]=(0) AND ...).
	st := onlyStatement(t, testcorpus.Find(t, "issue1.sqlplan"))
	n := mustNode(t, st, 10)
	want := "BASE_CONTACTS.LIMBO=(0)\n  AND BASE_CONTACTS.CUSTOMERID=(1)"
	found := false
	for _, p := range n.Predicates {
		if p.Kind == "residual" {
			found = true
			if p.Formatted != want {
				t.Errorf("issue1 node 10 residual Formatted = %q, want %q", p.Formatted, want)
			}
		}
	}
	if !found {
		t.Error("issue1 node 10: no residual predicate")
	}
}
