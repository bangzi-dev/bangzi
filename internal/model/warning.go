package model

// Warning kinds. A warning is a standing condition, not a failure, and the host
// remembers what it already said about each one.
const (
	WarningCert   = "cert"
	WarningDomain = "domain"
)

// warningBands are the day counts a warning is announced at on its way down.
// The configured threshold joins them, so an operator who asks to hear about a
// certificate 60 days out hears about it at 60, not only at 30.
var warningBands = []int{30, 14, 7, 3, 1}

// WarningBand reports the tightest band daysLeft falls into for a threshold, or
// zero when the condition is not inside the threshold at all. A threshold below
// a band simply skips it.
func WarningBand(daysLeft, threshold int) int {
	if threshold <= 0 || daysLeft > threshold {
		return 0
	}
	band := 0
	for _, candidate := range warningBands {
		if candidate > threshold {
			continue
		}
		if daysLeft <= candidate && (band == 0 || candidate < band) {
			band = candidate
		}
	}
	// The threshold is the widest band there is; a threshold narrower than the
	// fixed bands lands there.
	if threshold < band || band == 0 {
		return threshold
	}
	return band
}
