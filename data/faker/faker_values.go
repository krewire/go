package faker

import (
	"fmt"
	"math"
	"strings"
	"time"
)

func (f *Faker) Street() string {
	num := f.IntBetween(1, 999)
	name := f.Element(streetNames)
	return fmt.Sprintf("%s No. %d", name, num)
}

// City returns a random city name.
func (f *Faker) City() string {
	return f.Element(cities)
}

// State returns a state or province name.
func (f *Faker) State() string {
	return f.Element(states)
}

// ZipCode returns a 5-digit postal code.
func (f *Faker) ZipCode() string {
	return fmt.Sprintf("%05d", f.IntBetween(10000, 99999))
}

// Country returns a random country name.
func (f *Faker) Country() string {
	return f.Element(countries)
}

// Address returns a full multi-line or single-line address.
func (f *Faker) Address() string {
	return fmt.Sprintf("%s, %s, %s %s, %s",
		f.Street(),
		f.City(),
		f.State(),
		f.ZipCode(),
		f.Country(),
	)
}

// Latitude returns a geographic latitude (-90.0 to 90.0).
func (f *Faker) Latitude() float64 {
	lat := (f.float64() * 180.0) - 90.0
	return math.Round(lat*1000000) / 1000000
}

// Longitude returns a geographic longitude (-180.0 to 180.0).
func (f *Faker) Longitude() float64 {
	lng := (f.float64() * 360.0) - 180.0
	return math.Round(lng*1000000) / 1000000
}

// --- Company & Business ---

// Company returns a realistic company or organization name.
func (f *Faker) Company() string {
	prefix := f.Element(companyPrefixes)
	suffix := f.Element(companySuffixes)
	return prefix + " " + suffix
}

// JobTitle returns a realistic job title.
func (f *Faker) JobTitle() string {
	return f.Element(jobTitles)
}

// Department returns a business department name.
func (f *Faker) Department() string {
	return f.Element(departments)
}

// --- Commerce & Products ---

// ProductName returns a generated commercial product title.
func (f *Faker) ProductName() string {
	adj := f.Element(productAdjectives)
	mat := f.Element(productMaterials)
	typ := f.Element(productTypes)
	return fmt.Sprintf("%s %s %s", adj, mat, typ)
}

// Price returns a random price between min and max rounded to two decimal places.
func (f *Faker) Price(min, max float64) float64 {
	if min > max {
		min, max = max, min
	}
	p := min + f.float64()*(max-min)
	return math.Round(p*100) / 100
}

// CreditCardNumber returns a dummy 16-digit credit card number.
func (f *Faker) CreditCardNumber() string {
	return fmt.Sprintf("4%03d-%04d-%04d-%04d",
		f.IntBetween(100, 999),
		f.IntBetween(1000, 9999),
		f.IntBetween(1000, 9999),
		f.IntBetween(1000, 9999),
	)
}

// CurrencyCode returns a 3-letter currency code.
func (f *Faker) CurrencyCode() string {
	currencies := []string{"USD", "IDR", "EUR", "GBP", "JPY", "SGD", "AUD", "CAD"}
	return currencies[f.intn(len(currencies))]
}

// --- Text & Content ---

// Word returns a single random word.
func (f *Faker) Word() string {
	return f.Element(loremWords)
}

// Words returns n random words.
func (f *Faker) Words(n int) []string {
	if n <= 0 {
		return nil
	}
	out := make([]string, n)
	for i := 0; i < n; i++ {
		out[i] = f.Word()
	}
	return out
}

// Sentence returns a capitalized sentence ending with a period.
func (f *Faker) Sentence() string {
	count := f.IntBetween(6, 14)
	words := f.Words(count)
	if len(words) == 0 {
		return "Lorem ipsum dolor sit amet."
	}
	first := strings.ToUpper(string(words[0][0])) + words[0][1:]
	words[0] = first
	return strings.Join(words, " ") + "."
}

// Paragraph returns a multi-sentence paragraph.
func (f *Faker) Paragraph() string {
	count := f.IntBetween(3, 6)
	sentences := make([]string, count)
	for i := 0; i < count; i++ {
		sentences[i] = f.Sentence()
	}
	return strings.Join(sentences, " ")
}

// Paragraphs returns n paragraphs joined by double newlines.
func (f *Faker) Paragraphs(n int) string {
	if n <= 0 {
		return ""
	}
	paras := make([]string, n)
	for i := 0; i < n; i++ {
		paras[i] = f.Paragraph()
	}
	return strings.Join(paras, "\n\n")
}

// --- Numbers & Booleans ---

// IntBetween returns a random integer in [min, max].
func (f *Faker) IntBetween(min, max int) int {
	if min > max {
		min, max = max, min
	}
	diff := max - min + 1
	return min + f.intn(diff)
}

// Int64Between returns a random int64 in [min, max].
func (f *Faker) Int64Between(min, max int64) int64 {
	if min > max {
		min, max = max, min
	}
	diff := max - min + 1
	f.mu.Lock()
	defer f.mu.Unlock()
	return min + f.rng.Int63n(diff)
}

// FloatBetween returns a random float in [min, max].
func (f *Faker) FloatBetween(min, max float64) float64 {
	if min > max {
		min, max = max, min
	}
	return min + f.float64()*(max-min)
}

// Bool returns a random boolean with 50/50 probability.
func (f *Faker) Bool() bool {
	return f.intn(2) == 1
}

// BoolWithChance returns true with probability p (0-100%).
func (f *Faker) BoolWithChance(percent int) bool {
	if percent <= 0 {
		return false
	}
	if percent >= 100 {
		return true
	}
	return f.intn(100) < percent
}

// --- Dates & Times ---

// Date returns a random date within the last 5 years up to today.
func (f *Faker) Date() time.Time {
	now := time.Now()
	start := now.AddDate(-5, 0, 0)
	return f.DateBetween(start, now)
}

// PastDate returns a date between 1 year ago and now.
func (f *Faker) PastDate() time.Time {
	now := time.Now()
	start := now.AddDate(-1, 0, 0)
	return f.DateBetween(start, now)
}

// FutureDate returns a date between tomorrow and 2 years from now.
func (f *Faker) FutureDate() time.Time {
	now := time.Now()
	start := now.AddDate(0, 0, 1)
	end := now.AddDate(2, 0, 0)
	return f.DateBetween(start, end)
}

// DateBetween returns a random time between start and end.
func (f *Faker) DateBetween(start, end time.Time) time.Time {
	if start.After(end) {
		start, end = end, start
	}
	delta := end.Unix() - start.Unix()
	if delta <= 0 {
		return start
	}
	f.mu.Lock()
	sec := f.rng.Int63n(delta)
	f.mu.Unlock()
	return start.Add(time.Duration(sec) * time.Second)
}
