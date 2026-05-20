package catalog

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

var (
	ErrNotFound      = errors.New("product not found")
	ErrDuplicateSKU  = errors.New("SKU already exists")
)

type Store struct {
	mu       sync.RWMutex
	products map[string]*Product    // id → core product
	media    map[string]*mediaEntry // id → media
	skuIndex map[string]string      // sku → id
	ids      []string               // insertion order (for stable pagination)
}

func NewStore() *Store {
	return &Store{
		products: make(map[string]*Product),
		media:    make(map[string]*mediaEntry),
		skuIndex: make(map[string]string),
	}
}

type CreateInput struct {
	Name      string
	SKU       string
	ImageURLs []string
	VideoURLs []string
}

func (s *Store) Create(in CreateInput) (*ProductDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.skuIndex[in.SKU]; exists {
		return nil, ErrDuplicateSKU
	}

	id := newID()
	p := &Product{
		ID:        id,
		Name:      in.Name,
		SKU:       in.SKU,
		CreatedAt: time.Now().UTC(),
	}
	imgs := cloneSlice(in.ImageURLs)
	vids := cloneSlice(in.VideoURLs)

	s.products[id] = p
	s.media[id] = &mediaEntry{imageURLs: imgs, videoURLs: vids}
	s.skuIndex[in.SKU] = id
	s.ids = append(s.ids, id)

	return toDetail(p, s.media[id]), nil
}

func (s *Store) List(offset, limit int) ListResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()

	total := len(s.ids)
	if offset >= total {
		return ListResponse{Products: []ProductSummary{}, Total: total, Limit: limit, Offset: offset}
	}

	end := offset + limit
	if end > total {
		end = total
	}
	page := s.ids[offset:end]

	summaries := make([]ProductSummary, 0, len(page))
	for _, id := range page {
		p := s.products[id]
		m := s.media[id]
		sum := ProductSummary{
			ID:         p.ID,
			Name:       p.Name,
			SKU:        p.SKU,
			ImageCount: len(m.imageURLs),
			VideoCount: len(m.videoURLs),
			CreatedAt:  p.CreatedAt,
		}
		if len(m.imageURLs) > 0 {
			sum.ThumbnailURL = m.imageURLs[0]
		}
		summaries = append(summaries, sum)
	}

	return ListResponse{Products: summaries, Total: total, Limit: limit, Offset: offset}
}

func (s *Store) Get(id string) (*ProductDetail, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.products[id]
	if !ok {
		return nil, ErrNotFound
	}
	return toDetail(p, s.media[id]), nil
}

type AddMediaInput struct {
	ImageURLs []string
	VideoURLs []string
}

func (s *Store) AddMedia(id string, in AddMediaInput) (*ProductDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.products[id]
	if !ok {
		return nil, ErrNotFound
	}
	m := s.media[id]
	m.imageURLs = append(m.imageURLs, in.ImageURLs...)
	m.videoURLs = append(m.videoURLs, in.VideoURLs...)

	return toDetail(p, m), nil
}

func toDetail(p *Product, m *mediaEntry) *ProductDetail {
	imgs := cloneSlice(m.imageURLs)
	vids := cloneSlice(m.videoURLs)
	if imgs == nil {
		imgs = []string{}
	}
	if vids == nil {
		vids = []string{}
	}
	return &ProductDetail{
		ID:        p.ID,
		Name:      p.Name,
		SKU:       p.SKU,
		CreatedAt: p.CreatedAt,
		ImageURLs: imgs,
		VideoURLs: vids,
	}
}

func cloneSlice(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	c := make([]string, len(s))
	copy(c, s)
	return c
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant bits
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}
