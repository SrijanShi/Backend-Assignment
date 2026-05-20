package catalog_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"source-asia/catalog"
)

func newServer() http.Handler {
	store := catalog.NewStore()
	h := catalog.NewHandler(store)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /products", h.HandleCreate)
	mux.HandleFunc("GET /products", h.HandleList)
	mux.HandleFunc("GET /products/{id}", h.HandleGet)
	mux.HandleFunc("POST /products/{id}/media", h.HandleAddMedia)
	return mux
}

func createProduct(t *testing.T, srv http.Handler, body map[string]any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/products", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	return rr.Code, resp
}

// Creating a product returns 201 with an assigned id and full URL arrays.
func TestCreate_Success(t *testing.T) {
	srv := newServer()
	code, resp := createProduct(t, srv, map[string]any{
		"name":       "Widget A",
		"sku":        "SKU-001",
		"image_urls": []string{"https://cdn.example.com/img1.jpg"},
		"video_urls": []string{"https://cdn.example.com/demo.mp4"},
	})
	if code != http.StatusCreated {
		t.Fatalf("want 201, got %d", code)
	}
	if resp["id"] == "" {
		t.Error("response must include id")
	}
	imgs, _ := resp["image_urls"].([]any)
	if len(imgs) != 1 {
		t.Errorf("want 1 image_url, got %d", len(imgs))
	}
}

// Duplicate SKU returns 409.
func TestCreate_DuplicateSKU(t *testing.T) {
	srv := newServer()
	createProduct(t, srv, map[string]any{"name": "A", "sku": "SKU-001"})
	code, _ := createProduct(t, srv, map[string]any{"name": "B", "sku": "SKU-001"})
	if code != http.StatusConflict {
		t.Fatalf("want 409, got %d", code)
	}
}

// Empty name/sku returns 400.
func TestCreate_Validation(t *testing.T) {
	srv := newServer()
	cases := []map[string]any{
		{"sku": "SKU-001"},                          // missing name
		{"name": "", "sku": "SKU-001"},              // empty name
		{"name": "A"},                               // missing sku
		{"name": "A", "sku": ""},                    // empty sku
		{"name": "A", "sku": "SKU-X",
			"image_urls": []string{"not-a-url"}},   // invalid URL
		{"name": "A", "sku": "SKU-Y",
			"image_urls": make([]string, 21)},       // too many URLs (21 > 20)
	}
	// fill the 21-element slice with valid URLs
	cases[5]["image_urls"] = func() []string {
		s := make([]string, 21)
		for i := range s {
			s[i] = fmt.Sprintf("https://cdn.example.com/%d.jpg", i)
		}
		return s
	}()

	for i, body := range cases {
		code, _ := createProduct(t, srv, body)
		if code != http.StatusBadRequest {
			t.Errorf("case %d: want 400, got %d (body: %v)", i, code, body)
		}
	}
}

// GET /products must NOT include image_urls or video_urls arrays.
func TestList_NoURLArrays(t *testing.T) {
	srv := newServer()
	createProduct(t, srv, map[string]any{
		"name":       "Widget A",
		"sku":        "SKU-001",
		"image_urls": []string{"https://cdn.example.com/img1.jpg", "https://cdn.example.com/img2.jpg"},
		"video_urls": []string{"https://cdn.example.com/demo.mp4"},
	})

	req := httptest.NewRequest(http.MethodGet, "/products?limit=10&offset=0", nil)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rr.Code)
	}

	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)

	products, _ := resp["products"].([]any)
	if len(products) != 1 {
		t.Fatalf("want 1 product, got %d", len(products))
	}

	p := products[0].(map[string]any)
	if _, hasImages := p["image_urls"]; hasImages {
		t.Error("list response must not contain image_urls")
	}
	if _, hasVideos := p["video_urls"]; hasVideos {
		t.Error("list response must not contain video_urls")
	}
	if p["image_count"] != float64(2) {
		t.Errorf("image_count: want 2, got %v", p["image_count"])
	}
	if p["video_count"] != float64(1) {
		t.Errorf("video_count: want 1, got %v", p["video_count"])
	}
}

// GET /products/{id} must return full URL arrays.
func TestGet_FullURLs(t *testing.T) {
	srv := newServer()
	_, created := createProduct(t, srv, map[string]any{
		"name":       "Widget A",
		"sku":        "SKU-001",
		"image_urls": []string{"https://cdn.example.com/img1.jpg"},
	})
	id := created["id"].(string)

	req := httptest.NewRequest(http.MethodGet, "/products/"+id, nil)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rr.Code)
	}
	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)

	if _, hasImages := resp["image_urls"]; !hasImages {
		t.Error("detail response must contain image_urls")
	}
}

// GET /products/{id} for unknown id returns 404.
func TestGet_NotFound(t *testing.T) {
	srv := newServer()
	req := httptest.NewRequest(http.MethodGet, "/products/does-not-exist", nil)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rr.Code)
	}
}

// POST /products/{id}/media appends URLs to the product.
func TestAddMedia_Appends(t *testing.T) {
	srv := newServer()
	_, created := createProduct(t, srv, map[string]any{
		"name": "Widget A",
		"sku":  "SKU-001",
		"image_urls": []string{"https://cdn.example.com/img1.jpg"},
	})
	id := created["id"].(string)

	body, _ := json.Marshal(map[string]any{
		"image_urls": []string{"https://cdn.example.com/img2.jpg"},
	})
	req := httptest.NewRequest(http.MethodPost, "/products/"+id+"/media", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rr.Code)
	}
	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)
	imgs, _ := resp["image_urls"].([]any)
	if len(imgs) != 2 {
		t.Errorf("want 2 image_urls after append, got %d", len(imgs))
	}
}

// POST /products/{id}/media with empty body returns 400.
func TestAddMedia_EmptyBody(t *testing.T) {
	srv := newServer()
	_, created := createProduct(t, srv, map[string]any{"name": "A", "sku": "SKU-001"})
	id := created["id"].(string)

	body := `{"image_urls":[],"video_urls":[]}`
	req := httptest.NewRequest(http.MethodPost, "/products/"+id+"/media", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rr.Code)
	}
}

// POST /products/{id}/media for unknown id returns 404.
func TestAddMedia_NotFound(t *testing.T) {
	srv := newServer()
	body, _ := json.Marshal(map[string]any{"image_urls": []string{"https://cdn.example.com/img.jpg"}})
	req := httptest.NewRequest(http.MethodPost, "/products/no-such-id/media", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rr.Code)
	}
}

// Pagination: offset and limit are respected.
func TestList_Pagination(t *testing.T) {
	srv := newServer()
	for i := 0; i < 5; i++ {
		createProduct(t, srv, map[string]any{
			"name": fmt.Sprintf("Product %d", i),
			"sku":  fmt.Sprintf("SKU-%d", i),
		})
	}

	req := httptest.NewRequest(http.MethodGet, "/products?limit=2&offset=1", nil)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	var resp map[string]any
	json.NewDecoder(rr.Body).Decode(&resp)

	products, _ := resp["products"].([]any)
	if len(products) != 2 {
		t.Errorf("want 2 products (limit=2), got %d", len(products))
	}
	if resp["total"] != float64(5) {
		t.Errorf("total: want 5, got %v", resp["total"])
	}
}
