package document_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ubavic/bas-celik/v2/document"
)

var documentMedical1 = document.MedicalDocument{}
var documentMedical2 = document.MedicalDocument{
	InsurerBranch:          "Филијала Ниш",
	GivenNameLatin:         "Петар",
	ParentNameLatin:        "Арсеније",
	FamilyNameLatin:        "Петровић",
	Street:                 "Његошева",
	Number:                 "9",
	Apartment:              "5",
	Place:                  "Подгорица",
	Country:                "Црна Гора",
	PersonalNumber:         "01019950900200",
	DateOfBirth:            "01.01.1995",
	CarrierGivenNameLatin:  "Arsenije",
	CarrierFamilyNameLatin: "Petrović",
	CarrierGivenName:       "Арсеније",
	CarrierFamilyName:      "Петровић",
	CarrierRelationship:    "Дете",
	CarrierIdNumber:        "19071950123456",
	CarrierInsurantNumber:  "87654321",
	InsurantNumber:         "12345678",
	InsuranceStartDate:     "29.03.2014",
	CardId:                 "12345678901",
	DateOfIssue:            "01.02.2024",
	DateOfExpiry:           "01.02.2029",
	ValidUntil:             "01.02.2039",
	PermanentlyValid:       false,
	CarrierFamilyMember:    true,
	Gender:                 "Мушки",
	InsuranceDescription:   "Самостална занатске делатност",
	InsuranceBasisRZZO:     "123",
	TaxpayerName:           "Arsenije Petrović",
	TaxpayerResidence:      "Beograd",
	TaxpayerIdNumber:       "19071950123456",
}
var documentMedical3 = document.MedicalDocument{
	GivenNameLatin:  "Pablo Diego",
	FamilyNameLatin: "Ruiz Picasso",
	Street:          "Rue des Grands-Augustins",
	Place:           "Paris",
}

func Test_GetFullName_Medical(t *testing.T) {
	testCases := []struct {
		value    document.MedicalDocument
		expected string
	}{
		{
			value:    documentMedical1,
			expected: "",
		},
		{
			value:    documentMedical2,
			expected: "Петар, Арсеније, Петровић",
		},
		{
			value:    documentMedical3,
			expected: "Pablo Diego, Ruiz Picasso",
		},
	}

	for _, testCase := range testCases {
		result := testCase.value.GetFullName()
		if result != testCase.expected {
			t.Errorf("Expected '%s' but got '%s'", testCase.expected, result)
		}
	}
}

func Test_GetFullStreetAddress_Medical(t *testing.T) {
	testCases := []struct {
		value    document.MedicalDocument
		expected string
	}{
		{
			value:    documentMedical1,
			expected: "",
		},
		{
			value:    documentMedical2,
			expected: "Његошева, Број: 9 Стан: 5",
		},
		{
			value:    documentMedical3,
			expected: "Rue des Grands-Augustins",
		},
	}

	for _, testCase := range testCases {
		result := testCase.value.GetFullStreetAddress()
		if result != testCase.expected {
			t.Errorf("Expected '%s' but got '%s'", testCase.expected, result)
		}
	}
}

func Test_GetFullPlaceAddress_Medical(t *testing.T) {
	testCases := []struct {
		value    document.MedicalDocument
		expected string
	}{
		{
			value:    documentMedical1,
			expected: "",
		},
		{
			value:    documentMedical2,
			expected: "Подгорица, Црна Гора",
		},
		{
			value:    documentMedical3,
			expected: "Paris",
		},
	}

	for _, testCase := range testCases {
		result := testCase.value.GetFullPlaceAddress()
		if result != testCase.expected {
			t.Errorf("Expected '%s' but got '%s'", testCase.expected, result)
		}
	}
}

func Test_BuildPdfMedical(t *testing.T) {
	setDocumentConfigFromLocalFiles(t)

	_, _, err := documentMedical1.BuildPdf()
	if err != nil {
		t.Errorf("Unexpected error %v", err)
	}

	_, _, err = documentMedical2.BuildPdf()
	if err != nil {
		t.Errorf("Unexpected error %v", err)
	}
}

func Test_GetExpiryDateFromRfzo(t *testing.T) {
	err := documentMedical1.UpdateValidUntilDateFromRfzo(t.Context())
	if err != document.ErrInvalidCardNo {
		t.Errorf("Expected the InvalidCardNo error but got %v", err)
	}

	err = documentMedical2.UpdateValidUntilDateFromRfzo(t.Context())
	if err != document.ErrInvalidInsuranceNo {
		t.Errorf("Expected the InvalidInsuranceNo error but got %v", err)
	}

}

func Test_GetExpiryDateFromRfzoStopsWhenContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	doc := document.MedicalDocument{
		CardId:         "12345678901",
		InsurantNumber: "12345678901",
		ValidUntil:     "01.01.2020.",
	}

	// A request that is cancelled before it starts fails at once, without
	// reaching the network.
	err := doc.UpdateValidUntilDateFromRfzo(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Expected the Canceled error but got %v", err)
	}

	if doc.ValidUntil != "01.01.2020." {
		t.Errorf("A failed update changed the date to %q", doc.ValidUntil)
	}

	// The validation of the numbers comes before anything else.
	err = documentMedical1.UpdateValidUntilDateFromRfzo(ctx)
	if err != document.ErrInvalidCardNo {
		t.Errorf("Expected the InvalidCardNo error but got %v", err)
	}
}

func Test_parseDateFromRfzoResponse(t *testing.T) {
	_, err := document.ParseValidUntilDateFromRfzoResponse("[]")
	if err != document.ErrNoDataFound {
		t.Errorf("Expected the NoDataFound error but got %v", err)
	}

	_, err = document.ParseValidUntilDateFromRfzoResponse("")
	if err == nil {
		t.Errorf("Expected a decoding error but got none")
	}

	date, err := document.ParseValidUntilDateFromRfzoResponse(`[{"overena_do_poslednja":"3.4.2025","ustanova_naziv":"Ispostava Stari Grad"}]`)
	if err != nil {
		t.Errorf("Expected no error but got %v", err)
	}

	if date != "3.4.2025." {
		t.Errorf("Expected date `3.4.2025.` but got `%s`", date)
	}

	date, err = document.ParseValidUntilDateFromRfzoResponse(`[{"overena_do_poslednja":"31.12.2023."}]`)
	if err != nil {
		t.Errorf("Expected no error but got %v", err)
	}

	if date != "31.12.2023." {
		t.Errorf("Expected date `31.12.2023.` but got `%s`", date)
	}
}

func Test_parseApiKeyFromRfzoPage(t *testing.T) {
	_, err := document.ParseApiKeyFromRfzoPage("<html></html>")
	if err != document.ErrNoApiKeyFound {
		t.Errorf("Expected the NoApiKeyFound error but got %v", err)
	}

	key, err := document.ParseApiKeyFromRfzoPage(`const response = await fetch(apiUrl, {
    headers: {
        'X-API-Secret': 'ab12cd34-0000-1111-2222-333344445555'
    }
});`)
	if err != nil {
		t.Errorf("Expected no error but got %v", err)
	}

	if key != "ab12cd34-0000-1111-2222-333344445555" {
		t.Errorf("Expected key `ab12cd34-0000-1111-2222-333344445555` but got `%s`", key)
	}
}
