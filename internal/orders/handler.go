package orders

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/Racemir/e-commerce/internal/auth"
	"github.com/Racemir/e-commerce/internal/cart"
	"github.com/Racemir/e-commerce/internal/products"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// Handler, orders paketinin HTTP işleyicilerini ve bağımlılıklarını taşır.
type Handler struct {
	DB  *pgxpool.Pool
	RDB *redis.Client
}

// NewHandler, orders.Handler oluşturup geri döndürür.
func NewHandler(db *pgxpool.Pool, rdb *redis.Client) *Handler {
	return &Handler{DB: db, RDB: rdb}
}

// GetOrder, oturum açmış kullanıcının belirli bir siparişini döndürür.
// Resource Ownership Kontrolü:
//
//	JWT middleware tarafından context'e yazılan userID ile
//	URL'den okunan orderID birlikte sorgulanır.
//	Kullanıcı yalnızca kendi siparişine erişebilir (403 Forbidden).
func (h *Handler) GetOrder(w http.ResponseWriter, r *http.Request) {

	// URL'den order ID'sini oku
	// Beklenen path: /api/orders/{id}
	// Go 1.22+ net/http ile r.PathValue("id") kullanılır.
	orderIDStr := r.PathValue("id")
	orderID, convErr := strconv.Atoi(orderIDStr)
	if convErr != nil || orderID <= 0 {
		http.Error(w, "Invalid order ID/Geçersiz sipariş ID'si", http.StatusBadRequest)
		return
	}

	// JWT context'inden kullanıcıyı oku (RequireAuth middleware tarafından set edildi)
	userRaw := r.Context().Value(auth.UserFromContext)
	if userRaw == nil {
		http.Error(w, "Unauthorized/Giriş yapılmamış", http.StatusUnauthorized)
		return
	}
	// Güvenli tip dönüşümü kontrolü (Type Assertion)
	currentUser, ok := userRaw.(*auth.User)
	if !ok {
		http.Error(w, "Internal Server Error/Kullanıcı bilgisi okunamadı", http.StatusInternalServerError)
		return
	}

	// Resource Ownership Kontrolü
	// Sorgu: orders tablosunda hem id=$1 hem user_id=$2 eşleşmeli.
	// Eşleşme yoksa pgx.ErrNoRows döner → bu siparişe erişim yasak (403).
	order, dbErr := GetOrderByIDAndUser(r.Context(), h.DB, orderID, currentUser.ID)
	if dbErr != nil {
		if errors.Is(dbErr, pgx.ErrNoRows) {
			// Kayıt yok ya da başkasının siparişi → 403
			http.Error(w, "Forbidden/Bu siparişe erişim yetkiniz yok", http.StatusForbidden)
			return
		}
		// Beklenmedik veritabanı hatası → 500
		http.Error(w, "Internal Server Error/Sunucu hatası", http.StatusInternalServerError)
		return
	}

	// --- 4. Başarılı: Siparişi JSON olarak döndür ---
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(order)
}

// Checkout, giriş yapmış kullanıcının sepetinden sipariş ve banka havalesi ödemesi oluşturur.
// Fiyat ve stok veritabanından okunur. Başarılı checkout sonrası havale talimatı e-postası kuyruğa alınır.
func (h *Handler) Checkout(w http.ResponseWriter, r *http.Request) {
	userRaw := r.Context().Value(auth.UserFromContext)
	currentUser, ok := userRaw.(*auth.User)
	if !ok || currentUser == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	locale := r.URL.Query().Get("locale")
	if locale == "" {
		locale = "en"
	}

	cartID, cartErr := cart.GetOrCreateCart(r.Context(), h.DB, currentUser.ID)
	if cartErr != nil {
		http.Error(w, "Failed to load cart", http.StatusInternalServerError)
		return
	}

	response, slugs, checkoutErr := ExecuteCheckoutTransaction(r.Context(), h.DB, currentUser.ID, cartID, locale)
	if checkoutErr != nil {
		msg := checkoutErr.Error()
		switch {
		case strings.Contains(msg, "cart is empty"):
			http.Error(w, "Cart is empty", http.StatusUnprocessableEntity)
		case strings.Contains(msg, "insufficient stock"), strings.Contains(msg, "not available"):
			http.Error(w, msg, http.StatusConflict)
		default:
			log.Printf("order_checkout_failed user_id=%d err=%v", currentUser.ID, checkoutErr)
			http.Error(w, "Checkout failed", http.StatusInternalServerError)
		}
		return
	}

	for _, slug := range slugs {
		if cacheErr := products.InvalidateProductCacheBySlug(r.Context(), h.RDB, slug); cacheErr != nil {
			log.Printf("product_cache_invalidation_failed slug=%s err=%v", slug, cacheErr)
		}
	}

	queueErr := auth.QueueBankTransferInstructions(r.Context(), h.RDB, auth.BankTransferEmail{
		Email:         currentUser.Email,
		OrderID:       response.OrderID,
		Amount:        response.TotalAmount,
		Currency:      response.Currency,
		BankName:      response.Payment.BankName,
		AccountHolder: response.Payment.AccountHolder,
		IBAN:          response.Payment.IBAN,
		ReferenceCode: response.Payment.ReferenceCode,
	})
	if queueErr != nil {
		log.Printf("email_job_failed type=send_bank_transfer_instructions order_id=%d err=%v", response.OrderID, queueErr)
	}

	log.Printf("order_created order_id=%d user_id=%d total_amount=%d currency=%s", response.OrderID, currentUser.ID, response.TotalAmount, response.Currency)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(response)
}
