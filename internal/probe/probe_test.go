package probe

import (
	"strings"
	"testing"
	"time"
)

func TestParseWhoisDate(t *testing.T) {
	cases := []struct {
		name  string
		raw   string
		tld   string
		want  time.Time
		fails bool
	}{
		{
			name: "tcinet paid-till",
			raw:  "2027-12-23T14:08:05Z",
			tld:  "ru",
			want: time.Date(2027, 12, 23, 14, 8, 5, 0, time.UTC),
		},
		{
			name: "tcinet without zone",
			raw:  "2027-07-31T18:27:08",
			tld:  "ru",
			want: time.Date(2027, 7, 31, 18, 27, 8, 0, time.UTC),
		},
		{
			name: "island of man US order",
			raw:  "12/12/2027 00:59:57",
			tld:  "im",
			want: time.Date(2027, 12, 12, 0, 59, 57, 0, time.UTC),
		},
		{
			name: "island of man day past 12",
			raw:  "27/11/2027 10:00:00",
			tld:  "im",
			want: time.Date(2027, 11, 27, 10, 0, 0, 0, time.UTC),
		},
		{
			name: "day first registry",
			raw:  "23/12/2027",
			tld:  "de",
			want: time.Date(2027, 12, 23, 0, 0, 0, 0, time.UTC),
		},
		{
			name:  "garbage",
			raw:   "not a date",
			tld:   "ru",
			fails: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseWhoisDate(tc.raw, tc.tld)
			if tc.fails {
				if err == nil {
					t.Fatalf("expected an error for %q, got %v", tc.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !got.Equal(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWhoisExpiry(t *testing.T) {
	body := `% TCI Whois Service. Terms of use:
domain:        ONLINETEAM.RU
state:         REGISTERED, DELEGATED, VERIFIED
registrar:     REGRU-RU
created:       2015-12-23T14:08:05Z
paid-till:     2027-12-23T14:08:05Z
free-date:     2028-01-23
source:        TCI
`
	expiry, registrar, err := whoisExpiry(body, "ru")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := time.Date(2027, 12, 23, 14, 8, 5, 0, time.UTC)
	if !expiry.Equal(want) {
		t.Fatalf("expiry got %v, want %v", expiry, want)
	}
	if !strings.Contains(registrar, "REGRU") {
		t.Fatalf("registrar got %q", registrar)
	}
}

func TestWhoisExpiryMissing(t *testing.T) {
	if _, _, err := whoisExpiry("domain: example.com\n", "com"); err == nil {
		t.Fatal("expected an error when the expiry field is absent")
	}
}

func TestRdapExpiry(t *testing.T) {
	body := []byte(`{
	  "objectClassName": "domain",
	  "ldhName": "d13.ovh",
	  "status": ["active"],
	  "events": [
	    {"eventAction": "registration", "eventDate": "2020-11-29T15:36:35Z"},
	    {"eventAction": "expiration", "eventDate": "2027-11-29T15:36:35Z"}
	  ],
	  "entities": [
	    {"roles": ["registrar"], "vcardArray": ["vcard", [["version", {}, "text", "4.0"], ["fn", {}, "text", "OVH SAS"]]]}
	  ]
	}`)

	expiry, registrar, err := rdapExpiry(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := time.Date(2027, 11, 29, 15, 36, 35, 0, time.UTC)
	if !expiry.Equal(want) {
		t.Fatalf("expiry got %v, want %v", expiry, want)
	}
	if registrar != "OVH SAS" {
		t.Fatalf("registrar got %q", registrar)
	}
}

func TestRdapExpiryMissing(t *testing.T) {
	if _, _, err := rdapExpiry([]byte(`{"events": []}`)); err == nil {
		t.Fatal("expected an error when there is no expiration event")
	}
}

func TestTLDOf(t *testing.T) {
	cases := map[string]string{
		"onlineteam.ru": "ru",
		"D13.OVH.":      "ovh",
		"example.co.uk": "uk",
		"localhost":     "localhost",
	}
	for domain, want := range cases {
		if got := tldOf(domain); got != want {
			t.Errorf("tldOf(%q) = %q, want %q", domain, got, want)
		}
	}
}
