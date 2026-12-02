package enhance

import "testing"

func TestRepairSplitWords(t *testing.T) {
	cases := []struct{ original, cleaned, want string }{
		{
			"Le indagini di Cassini su questi fenomenici permetteranno di capire",
			"Le indagini di Cassini su questi fenomeni ci permetteranno di capire",
			"Le indagini di Cassini su questi fenomenici permetteranno di capire",
		},
		{
			"Fenomenici",
			"Fenomeni ci",
			"Fenomenici",
		},
		{
			"fenomenici.",
			"fenomeni ci.",
			"fenomenici.",
		},
		{
			"una bella giornata di sole",
			"una bella giornata di sole",
			"una bella giornata di sole",
		},
		{
			"la missione europea nel sistema solare",
			"la missione europea nel sistema solare",
			"la missione europea nel sistema solare",
		},
	}
	for _, c := range cases {
		if got := repairSplitWords(c.original, c.cleaned); got != c.want {
			t.Errorf("repairSplitWords(%q, %q) = %q, atteso %q", c.original, c.cleaned, got, c.want)
		}
	}
}
