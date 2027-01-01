package memory

import (
	"fmt"
	"regexp"
	"strconv"
)

// In MiB.
type Amount int32

var (
	validAmount = regexp.MustCompile(`^([1-9][0-9]{0,5}) ?(MiB|GiB)$`)
	nothing     = regexp.MustCompile(`^0( ?(MiB|GiB))?$`)
)

func Parse(text string) (Amount, error) {
	parts := validAmount.FindStringSubmatch(text)
	if parts == nil {
		return 0, fmt.Errorf("%q is no amount of memory such as 512 MiB or 2 GiB", text)
	}
	amount, err := strconv.ParseInt(parts[1], 10, 32)
	if err != nil {
		return 0, err
	}
	if parts[2] == "GiB" {
		amount *= 1024
	}
	return Amount(amount), nil
}

func ParseOrZero(text string) (Amount, error) {
	if nothing.MatchString(text) {
		return 0, nil
	}
	return Parse(text)
}

func (a Amount) String() string {
	if a%1024 == 0 {
		return fmt.Sprintf("%d GiB", a/1024)
	}
	return fmt.Sprintf("%d MiB", a)
}
