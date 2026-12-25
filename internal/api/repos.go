package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/simonbalfe/clankr/internal/sandbox"
)

type repoCache struct {
	mu           sync.Mutex
	ns           []sandbox.ArtifactsNamespace
	nsAt         time.Time
	repos        map[string][]sandbox.ArtifactsRepo
	reposAt      map[string]time.Time
}

var artifactsCache = &repoCache{
	repos:   make(map[string][]sandbox.ArtifactsRepo),
	reposAt: make(map[string]time.Time),
}

func (s *Server) handleListNamespaces(w http.ResponseWriter, r *http.Request) {
	artifactsCache.mu.Lock()
	if time.Since(artifactsCache.nsAt) < 60*time.Second && artifactsCache.ns != nil {
		out := artifactsCache.ns
		artifactsCache.mu.Unlock()
		writeJSON(w, http.StatusOK, out)
		return
	}
	artifactsCache.mu.Unlock()

	ns, err := sandbox.NewArtifacts("").ListNamespaces(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if ns == nil {
		ns = []sandbox.ArtifactsNamespace{}
	}
	artifactsCache.mu.Lock()
	artifactsCache.ns = ns
	artifactsCache.nsAt = time.Now()
	artifactsCache.mu.Unlock()
	writeJSON(w, http.StatusOK, ns)
}

func (s *Server) handleListRepos(w http.ResponseWriter, r *http.Request) {
	ns := strings.TrimSpace(r.URL.Query().Get("namespace"))
	if ns == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("namespace query parameter is required"))
		return
	}
	artifactsCache.mu.Lock()
	if time.Since(artifactsCache.reposAt[ns]) < 60*time.Second && artifactsCache.repos[ns] != nil {
		out := artifactsCache.repos[ns]
		artifactsCache.mu.Unlock()
		writeJSON(w, http.StatusOK, out)
		return
	}
	artifactsCache.mu.Unlock()

	repos, err := sandbox.NewArtifacts("").ListRepos(r.Context(), ns)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if repos == nil {
		repos = []sandbox.ArtifactsRepo{}
	}
	artifactsCache.mu.Lock()
	artifactsCache.repos[ns] = repos
	artifactsCache.reposAt[ns] = time.Now()
	artifactsCache.mu.Unlock()
	writeJSON(w, http.StatusOK, repos)
}

func (s *Server) handleCreateRepo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	in.Namespace = strings.TrimSpace(in.Namespace)
	in.Name = strings.TrimSpace(in.Name)
	if in.Namespace == "" || in.Name == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("namespace and name are required"))
		return
	}
	repo, err := sandbox.NewArtifacts("").CreateRepo(r.Context(), in.Namespace, in.Name)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	artifactsCache.mu.Lock()
	delete(artifactsCache.repos, in.Namespace)
	delete(artifactsCache.reposAt, in.Namespace)
	artifactsCache.nsAt = time.Time{}
	artifactsCache.mu.Unlock()
	writeJSON(w, http.StatusCreated, repo)
}
