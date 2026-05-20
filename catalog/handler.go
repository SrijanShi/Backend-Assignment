package catalog

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"source-asia/httputil"
)

const (
	maxURLsPerRequest = 20
	maxURLLength      = 2048
	defaultLimit      = 20
	maxLimit          = 100
)

type Handler struct {
	store *Store
}

func NewHandler(store *Store) *Handler {
	return &Handler{store: store}
}

// --- POST /products ---

type createProductRequest struct {
	Name      string   `json:"name"`
	SKU       string   `json:"sku"`
	ImageURLs []string `json:"image_urls"`
	VideoURLs []string `json:"video_urls"`
}

func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	var req createProductRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if strings.TrimSpace(req.Name) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "name is required and must be non-empty")
		return
	}
	if strings.TrimSpace(req.SKU) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "sku is required and must be non-empty")
		return
	}

	if err := validateURLList(req.ImageURLs, "image_urls"); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateURLList(req.VideoURLs, "video_urls"); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	detail, err := h.store.Create(CreateInput{
		Name:      strings.TrimSpace(req.Name),
		SKU:       strings.TrimSpace(req.SKU),
		ImageURLs: req.ImageURLs,
		VideoURLs: req.VideoURLs,
	})
	if err != nil {
		if errors.Is(err, ErrDuplicateSKU) {
			httputil.WriteError(w, http.StatusConflict, "SKU already exists")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	httputil.WriteJSON(w, http.StatusCreated, detail)
}

// --- GET /products ---

func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := parsePagination(r.URL.Query())
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, h.store.List(offset, limit))
}

// --- GET /products/{id} ---

func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	detail, err := h.store.Get(id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "product not found")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, detail)
}

// --- POST /products/{id}/media ---

type addMediaRequest struct {
	ImageURLs []string `json:"image_urls"`
	VideoURLs []string `json:"video_urls"`
}

func (h *Handler) HandleAddMedia(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var req addMediaRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if len(req.ImageURLs) == 0 && len(req.VideoURLs) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "at least one of image_urls or video_urls must be provided and non-empty")
		return
	}

	if err := validateURLList(req.ImageURLs, "image_urls"); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateURLList(req.VideoURLs, "video_urls"); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	detail, err := h.store.AddMedia(id, AddMediaInput{
		ImageURLs: req.ImageURLs,
		VideoURLs: req.VideoURLs,
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "product not found")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, detail)
}

// --- helpers ---

func validateURLList(urls []string, field string) error {
	if len(urls) > maxURLsPerRequest {
		return errors.New(field + ": maximum 20 URLs per request")
	}
	for _, u := range urls {
		if len(u) > maxURLLength {
			return errors.New(field + ": URL exceeds maximum length of 2048 characters")
		}
		parsed, err := url.ParseRequestURI(u)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return errors.New(field + ": invalid URL \"" + u + "\", must start with http:// or https://")
		}
	}
	return nil
}

func parsePagination(q url.Values) (limit, offset int, err error) {
	limit = defaultLimit
	offset = 0

	if v := q.Get("limit"); v != "" {
		limit, err = strconv.Atoi(v)
		if err != nil || limit < 1 {
			return 0, 0, errors.New("limit must be a positive integer")
		}
		if limit > maxLimit {
			limit = maxLimit
		}
	}
	if v := q.Get("offset"); v != "" {
		offset, err = strconv.Atoi(v)
		if err != nil || offset < 0 {
			return 0, 0, errors.New("offset must be a non-negative integer")
		}
	}
	return limit, offset, nil
}
