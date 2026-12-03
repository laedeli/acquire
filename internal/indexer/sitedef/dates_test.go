package sitedef

import (
	"strings"
	"testing"
)

// The date formats the collection of public definitions writes, each with a
// value as the format writes Thursday 2026-03-05 14:05:09 (at +03:00 where
// it has a zone), and the moment it names. A format without a year takes
// this year; one with a time alone, today.
var collectionDateFormats = []struct{ format, value, want string }{
	{"yyyy-MM-dd HH:mm:ss zzz", "2026-03-05 14:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"yyyy-MM-ddHH:mm:ss zzz", "2026-03-0514:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"MM/dd/yyyy HH:mm:ss zzz", "03/05/2026 14:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"yyyy-MM-dd HH:mm zzz", "2026-03-05 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"ddd, dd MMM yyyy HH:mm:ss zzz", "Thu, 05 Mar 2026 14:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"dd-MM-yyyy HH:mm", "05-03-2026 14:05", "2026-03-05T14:05:00Z"},
	{"dd.MM.yyyy HH:mm:ss zzz", "05.03.2026 14:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"MMM dd yyyy, HH:mm", "Mar 05 2026, 14:05", "2026-03-05T14:05:00Z"},
	{"yyyy-MM-ddHH:mm:ss", "2026-03-0514:05:09", "2026-03-05T14:05:09Z"},
	{"dd/MM/yyyy", "05/03/2026", "2026-03-05T00:00:00Z"},
	{"yyyy-MM-dd zzz", "2026-03-05 +03:00", "2026-03-04T21:00:00Z"},
	{"dd.MM.yyyy HH:mm zzz", "05.03.2026 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"yyyy/MM/dd zzz", "2026/03/05 +03:00", "2026-03-04T21:00:00Z"},
	{"MMM d yyyy hh:mm tt", "Mar 5 2026 02:05 PM", "2026-03-05T14:05:00Z"},
	{"yyyy-MM-dd HH:mm:ss", "2026-03-05 14:05:09", "2026-03-05T14:05:09Z"},
	{"dd/MM/yyyy zzz", "05/03/2026 +03:00", "2026-03-04T21:00:00Z"},
	{"dd-MM-yyyy HH:mm zzz", "05-03-2026 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"dd MMM yyyy, HH:mm zzz", "05 Mar 2026, 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"yyyy/MM/dd HH:mm zzz", "2026/03/05 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"yyyy-MM-dd", "2026-03-05", "2026-03-05T00:00:00Z"},
	{"dd.MM.yyyy HH:mm:ss", "05.03.2026 14:05:09", "2026-03-05T14:05:09Z"},
	{"dd.MM.yyyy HH:mm", "05.03.2026 14:05", "2026-03-05T14:05:00Z"},
	{"dd-MM-yyyyHH:mm:ss", "05-03-202614:05:09", "2026-03-05T14:05:09Z"},
	{"d/M/yyyy HH:mm zzz", "5/3/2026 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"d-MM-yyyy, HH:mm zzz", "5-03-2026, 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"d MMMM yyyy HH:mm:ss zzz", "5 March 2026 14:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"d MMM yy HH:mm:ss zzz", "5 Mar 26 14:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"MMMM dd yyyy HH:mm:ss", "March 05 2026 14:05:09", "2026-03-05T14:05:09Z"},
	{"MMM dd, yyyy", "Mar 05, 2026", "2026-03-05T00:00:00Z"},
	{"MMM dd yyyy, HH:mm zzz", "Mar 05 2026, 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"MMM d, yyyy, h tt zzz", "Mar 5, 2026, 2 PM +03:00", "2026-03-05T11:00:00Z"},
	{"MMM d yyyy, HH:mm zzz", "Mar 5 2026, 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"yyyy-MM-ddHH:mm:sszzz", "2026-03-0514:05:09+03:00", "2026-03-05T11:05:09Z"},
	{"yyyy-MM-ddHH:mm zzz", "2026-03-0514:05 +03:00", "2026-03-05T11:05:00Z"},
	{"yyyy-MM-dd HH:mm", "2026-03-05 14:05", "2026-03-05T14:05:00Z"},
	{"yyMMdd HH:mm:ss", "260305 14:05:09", "2026-03-05T14:05:09Z"},
	{"yy/MM/dd", "26/03/05", "2026-03-05T00:00:00Z"},
	{"yy-MM-dd hh:mm:ss tt", "26-03-05 02:05:09 PM", "2026-03-05T14:05:09Z"},
	{"htt MMM. d", "2PM Mar. 5", "2026-03-05T14:00:00Z"},
	{"dddd, d. MMM, yyyy zzz", "Thursday, 5. Mar, 2026 +03:00", "2026-03-04T21:00:00Z"},
	{"dddd dd MMM yyyy", "Thursday 05 Mar 2026", "2026-03-05T00:00:00Z"},
	{"dd_MM_yyyy zzz", "05_03_2026 +03:00", "2026-03-04T21:00:00Z"},
	{"dd/MM/yyyy HH:mm:ss zzz", "05/03/2026 14:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"dd/MM/yyyy HH:mm zzz", "05/03/2026 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"dd/MM/yy HH:mm zzz", "05/03/26 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"dd.MM.yyyyHH:mm", "05.03.202614:05", "2026-03-05T14:05:00Z"},
	{"dd.MM.yyyy", "05.03.2026", "2026-03-05T00:00:00Z"},
	{"dd-MM-yyyyHH:mm:ss zzz", "05-03-202614:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"dd-MM-yyyy HH:mm:ss zzz", "05-03-2026 14:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"dd-MM-yyHH:mm", "05-03-2614:05", "2026-03-05T14:05:00Z"},
	{"dd MMM yyyy, HH:mm", "05 Mar 2026, 14:05", "2026-03-05T14:05:00Z"},
	{"dd MMM yyyy zzz", "05 Mar 2026 +03:00", "2026-03-04T21:00:00Z"},
	{"dd MMM yyyy HH:mm:ss", "05 Mar 2026 14:05:09", "2026-03-05T14:05:09Z"},
	{"dd MMM yy zzz", "05 Mar 26 +03:00", "2026-03-04T21:00:00Z"},
	{"dd MMM yy HH:mm:ss zzz", "05 Mar 26 14:05:09 +03:00", "2026-03-05T11:05:09Z"},
	{"d/MM/yy zzz", "5/03/26 +03:00", "2026-03-04T21:00:00Z"},
	{"d.MMMyyyyHH:mm", "5.Mar202614:05", "2026-03-05T14:05:00Z"},
	{"d.MM.yyyy HH:mm zzz", "5.03.2026 14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"d.M.yyyy  HH:mm zzz", "5.3.2026  14:05 +03:00", "2026-03-05T11:05:00Z"},
	{"d-MM-yyyy HH:mm", "5-03-2026 14:05", "2026-03-05T14:05:00Z"},
	{"d MMM yyyy  HH:mm", "5 Mar 2026  14:05", "2026-03-05T14:05:00Z"},
	{"d MMM yy", "5 Mar 26", "2026-03-05T00:00:00Z"},
	{"d MMM yy zzz", "5 Mar 26 +03:00", "2026-03-04T21:00:00Z"},
	{"MMM. d yy", "Mar. 5 26", "2026-03-05T00:00:00Z"},
	{"MMM d, yyyy, h:mm tt zzz", "Mar 5, 2026, 2:05 PM +03:00", "2026-03-05T11:05:00Z"},
	{"MMM d, yyyy zzz", "Mar 5, 2026 +03:00", "2026-03-04T21:00:00Z"},
	{"MMM d yyyyh:mm tt", "Mar 5 20262:05 PM", "2026-03-05T14:05:00Z"},
	{"MMM d yyyy hh:mm tt zzz", "Mar 5 2026 02:05 PM +03:00", "2026-03-05T11:05:00Z"},
	{"MMM d yyyy - h:mmtt zzz", "Mar 5 2026 - 2:05PM +03:00", "2026-03-05T11:05:00Z"},
	{"MM/dd HH:mm", "03/05 14:05", "2026-03-05T14:05:00Z"},
	{"MM.dd", "03.05", "2026-03-05T00:00:00Z"},
	{"HH:mm·d-MMM-yy zzz", "14:05·5-Mar-26 +03:00", "2026-03-05T11:05:00Z"},
	{"HH:mmd-MMM-yy zzz", "14:055-Mar-26 +03:00", "2026-03-05T11:05:00Z"},
	{"HH:mm:ssyyyy-MM-dd zzz", "14:05:092026-03-05 +03:00", "2026-03-05T11:05:09Z"},
	{"HH:mm:ssdd MMM yyyy", "14:05:0905 Mar 2026", "2026-03-05T14:05:09Z"},
	{"HH:mm:ss  dd/MM/yyyy", "14:05:09  05/03/2026", "2026-03-05T14:05:09Z"},
	{"HH:mm zzz", "14:05 +03:00", "2026-11-30T11:05:00Z"},
	{"HH:mm dd/MM/yyyy zzz", "14:05 05/03/2026 +03:00", "2026-03-05T11:05:00Z"},
	{"HH:mm dd-MMM-yyyy zzz", "14:05 05-Mar-2026 +03:00", "2026-03-05T11:05:00Z"},
	{"HH:mm dd-MM-yyyy", "14:05 05-03-2026", "2026-03-05T14:05:00Z"},
	{"HH:mm d-MMM-yy", "14:05 5-Mar-26", "2026-03-05T14:05:00Z"},
	{"/yyyy/MM/dd zzz", "/2026/03/05 +03:00", "2026-03-04T21:00:00Z"},
}

func TestTheCollectionsDateFormats(t *testing.T) {
	fixedNow(t)
	for _, c := range collectionDateFormats {
		values := []string{c.value}
		if strings.Contains(c.value, "+03:00") {
			// The zone in its other forms.
			values = append(values, strings.Replace(c.value, "+03:00", "+0300", 1), strings.Replace(c.value, "+03:00", "+03", 1))
		}
		for _, v := range values {
			got, err := applyFilters(v, []Filter{{Name: "dateparse", Args: []string{c.format}}}, testVars())
			if err != nil || got != c.want {
				t.Errorf("dateparse(%q) on %q = %q, %v; want %q", c.format, v, got, err, c.want)
			}
		}
	}
}

// A zone offset is read with or without its colon, or as a bare hour,
// whichever of z, zz and zzz the format names.
func TestZoneOffsetsInEveryForm(t *testing.T) {
	fixedNow(t)
	for _, c := range []struct{ format, value, want string }{
		{"ddd, dd MMM yyyy HH:mm:ss zzz", "Thu, 03 Dec 2026 15:56:44 +0800", "2026-12-03T07:56:44Z"},
		{"ddd, dd MMM yyyy HH:mm:ss zzz", "Thu, 03 Dec 2026 15:56:44 +0000", "2026-12-03T15:56:44Z"},
		{"ddd, dd MMM yyyy HH:mm:ss zzz", "Thu, 03 Dec 2026 15:56:44 +08:00", "2026-12-03T07:56:44Z"},
		{"ddd, dd MMM yyyy HH:mm:ss zzz", "Thu, 03 Dec 2026 15:56:44 +08", "2026-12-03T07:56:44Z"},
		{"yyyy-MM-dd HH:mm zzz", "2026-12-03 15:56 -0530", "2026-12-03T21:26:00Z"},
		{"yyyy-MM-dd HH:mm zz", "2026-12-03 15:56 +08", "2026-12-03T07:56:00Z"},
		{"yyyy-MM-dd HH:mm zz", "2026-12-03 15:56 +0800", "2026-12-03T07:56:00Z"},
		{"yyyy-MM-dd HH:mm zz", "2026-12-03 15:56 +08:00", "2026-12-03T07:56:00Z"},
		{"yyyy-MM-dd HH:mm z", "2026-12-03 15:56 -05", "2026-12-03T20:56:00Z"},
		{"yyyy-MM-dd HH:mm z", "2026-12-03 15:56 -05:30", "2026-12-03T21:26:00Z"},
	} {
		got, err := applyFilters(c.value, []Filter{{Name: "dateparse", Args: []string{c.format}}}, testVars())
		if err != nil || got != c.want {
			t.Errorf("dateparse(%q) on %q = %q, %v; want %q", c.format, c.value, got, err, c.want)
		}
	}
}

// The designator is read in either case, as the format matches it; a
// two-digit year is one from 1950 to 2049, as the format reads it.
func TestDesignatorsAndTwoDigitYears(t *testing.T) {
	fixedNow(t)
	for _, c := range []struct{ format, value, want string }{
		{"MMM d yyyy h:mm tt", "Nov 3 2026 2:05 pm", "2026-11-03T14:05:00Z"},
		{"MMM d yyyy h:mm tt", "Nov 3 2026 12:05 am", "2026-11-03T00:05:00Z"},
		{"htt MMM. d", "9am Mar. 5", "2026-03-05T09:00:00Z"},
		{"yy-MM-dd", "49-01-02", "2049-01-02T00:00:00Z"},
		{"yy-MM-dd", "50-01-02", "1950-01-02T00:00:00Z"},
		{"yy-MM-dd", "68-01-02", "1968-01-02T00:00:00Z"},
		{"yy-MM-dd", "26-01-02", "2026-01-02T00:00:00Z"},
	} {
		got, err := applyFilters(c.value, []Filter{{Name: "dateparse", Args: []string{c.format}}}, testVars())
		if err != nil || got != c.want {
			t.Errorf("dateparse(%q) on %q = %q, %v; want %q", c.format, c.value, got, err, c.want)
		}
	}
}
