package orders

import (
	"errors"
	"testing"
)

func TestCanSubmitTransfer(t *testing.T) {
	err := CanSubmitTransfer(OrderStatusPendingPayment, PaymentStatusAwaitingTransfer, PaymentMethodBankTransfer)
	if err != nil {
		t.Fatalf("awaiting transfer should be accepted, got %v", err)
	}

	cases := []struct {
		name          string
		orderStatus   string
		paymentStatus string
		method        string
		want          error
	}{
		{"approved payment", OrderStatusPendingPayment, PaymentStatusApproved, PaymentMethodBankTransfer, ErrPaymentAlreadyApproved},
		{"already submitted", OrderStatusPaymentReview, PaymentStatusSubmitted, PaymentMethodBankTransfer, ErrPaymentAlreadyInReview},
		{"cancelled order", OrderStatusCancelled, PaymentStatusAwaitingTransfer, PaymentMethodBankTransfer, ErrOrderCancelled},
		{"wrong method", OrderStatusPendingPayment, PaymentStatusAwaitingTransfer, "card", ErrNotBankTransfer},
		{"rejected stays closed for now", OrderStatusPendingPayment, PaymentStatusRejected, PaymentMethodBankTransfer, ErrPaymentCannotBeSubmitted},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CanSubmitTransfer(tc.orderStatus, tc.paymentStatus, tc.method)
			if !errors.Is(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseAmountToMinor(t *testing.T) {
	cases := []struct {
		raw     string
		want    int
		wantErr bool
	}{
		{raw: "1250.00", want: 125000},
		{raw: "1250.5", want: 125050},
		{raw: "1250", want: 125000},
		{raw: "0.50", want: 50},
		{raw: "0", wantErr: true},
		{raw: "0.00", wantErr: true},
		{raw: "-10.00", wantErr: true},
		{raw: "12,50", wantErr: true},
		{raw: "10.555", wantErr: true},
		{raw: "", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := ParseAmountToMinor(tc.raw)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidAmount) {
					t.Fatalf("got (%d, %v), want invalid amount", got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got (%d, %v), want %d", got, err, tc.want)
			}
		})
	}
}

func TestParseTransferSubmission(t *testing.T) {
	got, err := ParseTransferSubmission(TransferSubmissionRequest{
		ReferenceCode: " ORD-X9K24P ",
		TransferDate:  "2026-08-07",
		Amount:        "1250.00",
		SenderName:    " John Doe ",
		Note:          " Transfer completed. ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ReferenceCode != "ORD-X9K24P" || got.SenderName != "John Doe" || got.AmountMinor != 125000 {
		t.Fatalf("unexpected parsed submission: %+v", got)
	}
	if got.TransferDate.Format("2006-01-02") != "2026-08-07" {
		t.Fatalf("date = %s", got.TransferDate)
	}

	if _, err := ParseTransferSubmission(TransferSubmissionRequest{TransferDate: "07-08-2026", Amount: "10", SenderName: "A", ReferenceCode: "ORD-1"}); !errors.Is(err, ErrInvalidTransferDate) {
		t.Fatalf("bad date got %v", err)
	}
}
