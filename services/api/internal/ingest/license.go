package ingest

import (
	"regexp"
	"strings"
)

var (
	ccName = regexp.MustCompile(`(?i)^cc[ -]by(-sa)?[ -](\d\.\d)`)
	ccText = regexp.MustCompile(`(?i)\bcc[ -]?by\b|creative commons attribution`)
	cc0    = regexp.MustCompile(`(?i)\bcc[ -]?0\b|cc zero|public domain`)
	barred = regexp.MustCompile(`(?i)non[ -]?commercial|no[ -]?deriv|\bby-nc|\bby-nd|-nc\b|-nd\b|share[ -]?alike|by-sa`)
)

// MediaLicense normalises a Commons licence name. ok is false unless the
// licence clearly allows redistribution and adaptation.
func MediaLicense(short string) (string, bool) {
	s := strings.TrimSpace(short)
	if m := ccName.FindStringSubmatch(s); m != nil && !strings.Contains(strings.ToLower(s), "-n") {
		return "CC BY" + strings.ToUpper(m[1]) + " " + m[2], true
	}
	switch strings.ToLower(s) {
	case "cc0", "cc0 1.0":
		return "CC0 1.0", true
	case "public domain", "pd", "no restrictions":
		return "Public domain", true
	}
	return "", false
}

// DatasetLicense classifies an OBIS dataset's free-text rights statement.
// Anything unclear, non-commercial or share-alike is refused.
func DatasetLicense(rights string) (string, bool) {
	switch {
	case rights == "" || barred.MatchString(rights):
		return "", false
	case ccText.MatchString(rights):
		return "CC BY 4.0", true
	case cc0.MatchString(rights):
		return "CC0 1.0", true
	}
	return "", false
}
