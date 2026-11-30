package auth

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// EmailQueuePayload, Redis'e eklenecek e-posta işinin (job) JSON formatındaki yapısıdır.
type EmailQueuePayload struct {
	Type          string `json:"type"`
	Email         string `json:"email"`
	Token         string `json:"token,omitempty"`
	OrderID       int    `json:"order_id,omitempty"`
	Amount        int    `json:"amount,omitempty"`
	Currency      string `json:"currency,omitempty"`
	BankName      string `json:"bank_name,omitempty"`
	AccountHolder string `json:"account_holder,omitempty"`
	IBAN          string `json:"iban,omitempty"`
	ReferenceCode string `json:"reference_code,omitempty"`
}

// QueueVerificationEmail asenkron olarak doğrulama e-postası göndermek için
// gerekli olan işi (job) Redis kuyruğuna (email_queue) ekler.
// Worker uygulamasının bu kuyruktan işi alıp e-postayı göndermesini sağlar.
func QueueVerificationEmail(ctx context.Context, rdb *redis.Client, email, token string) error {

	emailJob := EmailQueuePayload{
		Type:  "send_verification_email",
		Email: email,
		Token: token,
	}

	jobJSON, marshalErr := json.Marshal(emailJob)
	if marshalErr != nil {
		return fmt.Errorf("failed to marshal email email job/E-posta işi hazırlanamadı: %w", marshalErr)
	}

	// "email_queue" isimli Redis listesinin solundan veriyi ekliyoruz.
	// Worker (işçi) uygulaması ise bu listeyi BRPOP ile sağdan okuyacak.
	pushErr := rdb.LPush(ctx, "email_queue", jobJSON).Err()
	if pushErr != nil {
		return fmt.Errorf("failed to push to Redis queue/Redis kuyruğuna gönderim başarısız oldu: %w", pushErr)
	}

	return nil
}

// QueuePasswordResetEmail asenkron olarak şifre sıfırlama e-postası göndermek için
// gerekli olan işi (job) Redis kuyruğuna (email_queue) ekler.
// Worker uygulamasının bu kuyruktan işi alıp şifre sıfırlama linkini içeren
// e-postayı ilgili kullanıcıya göndermesini sağlar.
func QueuePasswordResetEmail(ctx context.Context, rdb *redis.Client, email, token string) error {

	emailJob := EmailQueuePayload{
		Type:  "send_password_reset_email",
		Email: email,
		Token: token,
	}

	jobJSON, marshalErr := json.Marshal(emailJob)
	if marshalErr != nil {
		return fmt.Errorf("failed to marshal email email job/E-posta işi hazırlanamadı: %w", marshalErr)
	}

	// "email_queue" isimli Redis listesinin solundan veriyi ekliyoruz.
	// Worker (işçi) uygulaması ise bu listeyi BRPOP ile sağdan okuyacak.
	pushErr := rdb.LPush(ctx, "email_queue", jobJSON).Err()
	if pushErr != nil {
		return fmt.Errorf("failed to push to Redis queue/Redis kuyruğuna gönderim başarısız oldu: %w", pushErr)
	}

	return nil
}

// BankTransferEmail, checkout sonrası havale talimatı e-postasında gereken alanları taşır.
type BankTransferEmail struct {
	Email         string
	OrderID       int
	Amount        int
	Currency      string
	BankName      string
	AccountHolder string
	IBAN          string
	ReferenceCode string
}

// QueueBankTransferInstructions, sipariş sonrası banka havalesi talimatlarını e-posta kuyruğuna ekler.
func QueueBankTransferInstructions(ctx context.Context, rdb *redis.Client, mail BankTransferEmail) error {
	emailJob := EmailQueuePayload{
		Type:          "send_bank_transfer_instructions",
		Email:         mail.Email,
		OrderID:       mail.OrderID,
		Amount:        mail.Amount,
		Currency:      mail.Currency,
		BankName:      mail.BankName,
		AccountHolder: mail.AccountHolder,
		IBAN:          mail.IBAN,
		ReferenceCode: mail.ReferenceCode,
	}

	jobJSON, marshalErr := json.Marshal(emailJob)
	if marshalErr != nil {
		return fmt.Errorf("failed to marshal bank transfer email job: %w", marshalErr)
	}

	if pushErr := rdb.LPush(ctx, "email_queue", jobJSON).Err(); pushErr != nil {
		return fmt.Errorf("failed to push bank transfer email job: %w", pushErr)
	}

	return nil
}
