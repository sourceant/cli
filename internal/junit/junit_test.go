package junit

import (
	"os"
	"reflect"
	"testing"
)

// The same report the core's own test reads, with the same answer.
func TestAReportCountsOnlyTestsThatNameARequirement(t *testing.T) {
	report, err := os.Open("testdata/pytest-junit.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = report.Close() }()

	got, err := Outcomes(report)
	if err != nil {
		t.Fatal(err)
	}

	want := []Outcome{
		{RequirementID: "FR-PlaceOrder.charge", Outcome: "passed", Tests: []string{"test_shop::test_charges_the_card"}},
		{RequirementID: "FR-PlaceOrder.decline", Outcome: "failed", Tests: []string{"test_shop::test_declined_card_is_refused"}},
		{RequirementID: "can_retry", Outcome: "passed", Tests: []string{"test_shop::test_retry_limit[can_retry]"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}
