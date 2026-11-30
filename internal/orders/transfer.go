package orders

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Sipariş ve ödeme ayrı durum makineleridir.
// Müşteri "havaleyi yaptım" dediğinde ödeme approved, sipariş paid olmaz.
const (
	OrderStatusPendingPayment = "pending_payment"
	OrderStatusPaymentReview  = "payment_review"
	OrderStatusCancelled      = "cancelled"

	PaymentStatusAwaitingTransfer = "awaiting_transfer"
	PaymentStatusSubmitted        = "submitted"
	PaymentStatusApproved         = "approved"
	PaymentStatusRejected         = "rejected"

	PaymentMethodBankTransfer = "bank_transfer"
)

var (
	ErrNotBankTransfer          = errors.New("payment method is not bank transfer")
	ErrOrderCancelled           = errors.New("order is cancelled")
	ErrPaymentAlreadyApproved   = errors.New("payment has already been approved")
	ErrPaymentAlreadyInReview   = errors.New("payment is already waiting for review")
	ErrPaymentCannotBeSubmitted = errors.New("payment cannot accept a transfer notification")
	ErrInvalidAmount            = errors.New("invalid transfer amount")
	ErrInvalidTransferDate      = errors.New("invalid transfer date")
	ErrMissingReferenceCode     = errors.New("reference code is required")
	ErrMissingSenderName        = errors.New("sender name is required")
)

// TransferSubmissionRequest, HTTP gövdesinden gelen ham alanlardır.
// amount string tutulur çünkü "1250.00" JSON number olursa kuruş kaybolabilir.
type TransferSubmissionRequest struct {
	ReferenceCode string `json:"reference_code"`
	TransferDate  string `json:"transfer_date"`
	Amount        string `json:"amount"`
	SenderName    string `json:"sender_name"`
	Note          string `json:"note"`
}

// TransferSubmission, doğrulanmış ve veritabanına yazılmaya hazır bildirimdir.
// AmountMinor kuruştur: "1250.00" -> 125000.
type TransferSubmission struct {
	ReferenceCode string
	TransferDate  time.Time
	AmountMinor   int
	SenderName    string
	Note          string
}

// CanSubmitTransfer, mevcut kayıtlara bu bildirimin yapılıp yapılamayacağını söyler.
// Veritabanına gitmez. Handler önce sahiplik ve referans eşlemesini yapar, sonra bunu çağırır.
//
// İzin verilen tek geçiş şimdilik:
//
//	ödeme awaiting_transfer  ->  submitted
//	sipariş pending_payment  ->  payment_review
//
// rejected sonrası yeniden bildirim görevdeki 77. maddedir. Kapıyı burada kapatıyoruz;
// o maddeye gelince yalnızca bu fonksiyonun rejected dalı değişecek.
func CanSubmitTransfer(orderStatus, paymentStatus, paymentMethod string) error {
	if paymentMethod != PaymentMethodBankTransfer {
		return ErrNotBankTransfer
	}
	if orderStatus == OrderStatusCancelled {
		return ErrOrderCancelled
	}
	switch paymentStatus {
	case PaymentStatusApproved:
		return ErrPaymentAlreadyApproved
	case PaymentStatusSubmitted:
		return ErrPaymentAlreadyInReview
	case PaymentStatusAwaitingTransfer:
		if orderStatus != OrderStatusPendingPayment {
			return ErrPaymentCannotBeSubmitted
		}
		return nil
	default:
		return ErrPaymentCannotBeSubmitted
	}
}

// ParseTransferSubmission, istemciden gelen metni kontrol eder ve kuruşa çevirir.
func ParseTransferSubmission(req TransferSubmissionRequest) (TransferSubmission, error) {
	reference := strings.TrimSpace(req.ReferenceCode)
	if reference == "" {
		return TransferSubmission{}, ErrMissingReferenceCode
	}

	sender := strings.TrimSpace(req.SenderName)
	if sender == "" {
		return TransferSubmission{}, ErrMissingSenderName
	}

	amountMinor, err := ParseAmountToMinor(req.Amount)
	if err != nil {
		return TransferSubmission{}, err
	}

	transferDate, err := time.Parse("2006-01-02", strings.TrimSpace(req.TransferDate))
	if err != nil {
		return TransferSubmission{}, ErrInvalidTransferDate
	}

	return TransferSubmission{
		ReferenceCode: reference,
		TransferDate:  transferDate,
		AmountMinor:   amountMinor,
		SenderName:    sender,
		Note:          strings.TrimSpace(req.Note),
	}, nil
}

// ParseAmountToMinor, "1250.00" biçimini kuruşa çevirir.
// float kullanmıyoruz: 0.1 + 0.2 para hesabında kayar.
func ParseAmountToMinor(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, ",") || strings.HasPrefix(raw, "-") || strings.HasPrefix(raw, "+") {
		return 0, ErrInvalidAmount
	}

	parts := strings.Split(raw, ".")
	if len(parts) > 2 || !allDigits(parts[0]) {
		return 0, ErrInvalidAmount
	}

	kurusText := "00"
	if len(parts) == 2 {
		if len(parts[1]) == 0 || len(parts[1]) > 2 || !allDigits(parts[1]) {
			return 0, ErrInvalidAmount
		}
		kurusText = parts[1]
		if len(kurusText) == 1 {
			kurusText += "0"
		}
	}

	lira, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, ErrInvalidAmount
	}
	kurus, err := strconv.Atoi(kurusText)
	if err != nil {
		return 0, ErrInvalidAmount
	}
	if lira == 0 && kurus == 0 {
		return 0, ErrInvalidAmount
	}

	const maxInt = int(^uint(0) >> 1)
	if lira > (maxInt-kurus)/100 {
		return 0, ErrInvalidAmount
	}
	return lira*100 + kurus, nil
}

func allDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
