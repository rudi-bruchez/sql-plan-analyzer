package sqlserver

import "testing"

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
	}
	for _, c := range cases {
		if got := FormatPredicate(c.raw, c.aliases); got != c.want {
			t.Errorf("%s: FormatPredicate(%q) =\n%q\nwant\n%q", c.name, c.raw, got, c.want)
		}
	}
}
