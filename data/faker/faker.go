package faker

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	mathrand "math/rand"
	"strings"
	"sync"
	"time"
)

// Faker generates realistic pseudo-random fake data for testing and database seeding.
// It is thread-safe and can be deterministically seeded.
type Faker struct {
	mu  sync.Mutex
	rng *mathrand.Rand
}

var (
	defaultMu sync.Mutex
	defaultFk = New(time.Now().UnixNano())
)

// New initializes a new Faker instance with an optional seed.
func New(seed ...int64) *Faker {
	s := time.Now().UnixNano()
	if len(seed) > 0 && seed[0] != 0 {
		s = seed[0]
	}
	return &Faker{
		rng: mathrand.New(mathrand.NewSource(s)),
	}
}

// Seed resets the random seed of the default faker.
func Seed(seed int64) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	defaultFk = New(seed)
}

// SetSeed updates the random seed of this Faker instance.
func (f *Faker) SetSeed(seed int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rng = mathrand.New(mathrand.NewSource(seed))
}

func (f *Faker) intn(n int) int {
	if n <= 0 {
		return 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rng.Intn(n)
}

func (f *Faker) float64() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rng.Float64()
}

// Element returns a random element from a given slice.
func (f *Faker) Element(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return items[f.intn(len(items))]
}

// Shuffle returns a randomly shuffled copy of a slice.
func Shuffle[T any](f *Faker, items []T) []T {
	out := make([]T, len(items))
	copy(out, items)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rng.Shuffle(len(out), func(i, j int) {
		out[i], out[j] = out[j], out[i]
	})
	return out
}

// RandomElement returns a random element from any slice.
func RandomElement[T any](f *Faker, items []T) T {
	var zero T
	if len(items) == 0 {
		return zero
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return items[f.rng.Intn(len(items))]
}

// --- Person & Identity ---

// FirstName returns a random first name.
func (f *Faker) FirstName() string {
	return f.Element(firstNames)
}

// LastName returns a random last name.
func (f *Faker) LastName() string {
	return f.Element(lastNames)
}

// Name returns a random full name (first + last).
func (f *Faker) Name() string {
	return f.FirstName() + " " + f.LastName()
}

// Username returns a random username suitable for handles or login.
func (f *Faker) Username() string {
	first := strings.ToLower(f.FirstName())
	last := strings.ToLower(f.LastName())
	formats := []string{
		fmt.Sprintf("%s%s", first, last),
		fmt.Sprintf("%s_%s", first, last),
		fmt.Sprintf("%s%d", first, f.IntBetween(10, 999)),
		fmt.Sprintf("%s.%s%d", first, last, f.IntBetween(1, 99)),
	}
	return formats[f.intn(len(formats))]
}

// Email returns a realistic corporate or work email address.
func (f *Faker) Email() string {
	user := strings.ToLower(f.Username())
	domain := f.Element(domains)
	return fmt.Sprintf("%s@%s", user, domain)
}

// SafeEmail returns an email with a common public/free domain.
func (f *Faker) SafeEmail() string {
	user := strings.ToLower(f.Username())
	domain := f.Element(freeEmailDomains)
	return fmt.Sprintf("%s@%s", user, domain)
}

// Phone returns a formatted phone number.
func (f *Faker) Phone() string {
	formats := []string{
		fmt.Sprintf("+62 8%d-%d-%d", f.IntBetween(11, 99), f.IntBetween(1000, 9999), f.IntBetween(1000, 9999)),
		fmt.Sprintf("+1 (%d) %d-%d", f.IntBetween(200, 999), f.IntBetween(100, 999), f.IntBetween(1000, 9999)),
		fmt.Sprintf("08%d%d", f.IntBetween(11, 99), f.IntBetween(10000000, 99999999)),
	}
	return formats[f.intn(len(formats))]
}

// Gender returns a random gender.
func (f *Faker) Gender() string {
	genders := []string{"male", "female", "non-binary", "prefer-not-to-say"}
	return genders[f.intn(len(genders))]
}

// --- Internet & Tech ---

// Domain returns a random domain name.
func (f *Faker) Domain() string {
	return f.Element(domains)
}

// URL returns a full URL with HTTPS scheme.
func (f *Faker) URL() string {
	path := f.Slug()
	return fmt.Sprintf("https://%s/%s", f.Domain(), path)
}

// IPv4 returns a random valid IPv4 address.
func (f *Faker) IPv4() string {
	return fmt.Sprintf("%d.%d.%d.%d",
		f.IntBetween(1, 254),
		f.IntBetween(1, 254),
		f.IntBetween(1, 254),
		f.IntBetween(1, 254),
	)
}

// IPv6 returns a random IPv6 address.
func (f *Faker) IPv6() string {
	parts := make([]string, 8)
	for i := range parts {
		parts[i] = fmt.Sprintf("%04x", f.IntBetween(0, 0xffff))
	}
	return strings.Join(parts, ":")
}

// UserAgent returns a realistic browser User-Agent string.
func (f *Faker) UserAgent() string {
	return f.Element(userAgents)
}

// Slug returns a kebab-cased slug made of 2-4 random words.
func (f *Faker) Slug() string {
	count := f.IntBetween(2, 4)
	words := f.Words(count)
	return strings.ToLower(strings.Join(words, "-"))
}

// UUID returns a UUID v4 string.
func (f *Faker) UUID() string {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	if err != nil {
		// fallback to pseudo-random if crypto/rand fails
		f.mu.Lock()
		_, _ = f.rng.Read(b)
		f.mu.Unlock()
	}
	b[6] = (b[6] & 0x0f) | 0x40 // Version 4
	b[8] = (b[8] & 0x3f) | 0x80 // Variant 10
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]),
	)
}

// --- Address & Geography ---

// Street returns a street address name with number.
