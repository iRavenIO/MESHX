package pathcache

import (
	"sort"
	"sync"
	"time"
)

// PathCache stores top paths per Exit with deterministic ordering
type PathCache interface {
	// AddPath adds or updates a path
	AddPath(exitID NodeID, path *Path) error

	// GetPaths returns top N paths to exit, sorted by score descending (deterministic)
	GetPaths(exitID NodeID, n int) []*Path

	// UpdateMetrics updates path health metrics and recomputes score
	UpdateMetrics(pathID PathID, metrics *PathMetrics) error

	// Prune removes expired paths
	Prune(now time.Time) error

	// GetAllPaths returns all paths for diagnostics (sorted by score)
	GetAllPaths() []*Path
}

// PathCacheImpl is the in-memory implementation
type PathCacheImpl struct {
	mu      sync.RWMutex
	paths   map[NodeID][]*Path // exitID -> paths
	pathMap map[PathID]*Path   // pathID -> path (for quick lookup)
	scorer  *PathScorer
}

// NewPathCache creates a new path cache
func NewPathCache(weights ScoringWeights) *PathCacheImpl {
	return &PathCacheImpl{
		paths:   make(map[NodeID][]*Path),
		pathMap: make(map[PathID]*Path),
		scorer:  NewPathScorer(weights),
	}
}

// AddPath adds or updates a path
func (pc *PathCacheImpl) AddPath(exitID NodeID, path *Path) error {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	// Update score
	pc.scorer.UpdateScore(path, time.Now())

	// Check if path already exists
	if existing, ok := pc.pathMap[path.PathID]; ok {
		// Update existing path
		*existing = *path
	} else {
		// Add new path
		pc.paths[exitID] = append(pc.paths[exitID], path)
		pc.pathMap[path.PathID] = path
	}

	// Sort paths for this exit by score descending
	pc.sortPathsForExit(exitID)

	return nil
}

// GetPaths returns top N paths to exit, sorted by score descending (deterministic)
func (pc *PathCacheImpl) GetPaths(exitID NodeID, n int) []*Path {
	pc.mu.RLock()
	defer pc.mu.RUnlock()

	paths, ok := pc.paths[exitID]
	if !ok {
		return nil
	}

	// Paths are already sorted by score descending
	if len(paths) <= n {
		// Return copy of all paths
		result := make([]*Path, len(paths))
		copy(result, paths)
		return result
	}

	// Return top N
	result := make([]*Path, n)
	copy(result, paths[:n])
	return result
}

// UpdateMetrics updates path health metrics and recomputes score
func (pc *PathCacheImpl) UpdateMetrics(pathID PathID, metrics *PathMetrics) error {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	path, ok := pc.pathMap[pathID]
	if !ok {
		return ErrPathNotFound
	}

	// Update metrics
	path.Metrics = metrics
	path.LastProbe = time.Now()

	// Recompute score
	pc.scorer.UpdateScore(path, time.Now())

	// Re-sort paths for this exit
	pc.sortPathsForExit(path.ExitID)

	return nil
}

// Prune removes expired paths
func (pc *PathCacheImpl) Prune(now time.Time) error {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	// Collect expired path IDs
	expiredIDs := []PathID{}
	for pathID, path := range pc.pathMap {
		if path.IsExpired(now) {
			expiredIDs = append(expiredIDs, pathID)
		}
	}

	// Remove expired paths
	for _, pathID := range expiredIDs {
		path := pc.pathMap[pathID]
		delete(pc.pathMap, pathID)

		// Remove from exit's path list
		exitPaths := pc.paths[path.ExitID]
		for i, p := range exitPaths {
			if p.PathID == pathID {
				// Remove by swapping with last element
				exitPaths[i] = exitPaths[len(exitPaths)-1]
				exitPaths = exitPaths[:len(exitPaths)-1]
				break
			}
		}
		pc.paths[path.ExitID] = exitPaths
	}

	return nil
}

// GetAllPaths returns all paths for diagnostics (sorted by score)
func (pc *PathCacheImpl) GetAllPaths() []*Path {
	pc.mu.RLock()
	defer pc.mu.RUnlock()

	allPaths := []*Path{}
	for _, paths := range pc.paths {
		allPaths = append(allPaths, paths...)
	}

	// Sort by score descending
	sort.Slice(allPaths, func(i, j int) bool {
		// Primary: score descending
		if allPaths[i].Score != allPaths[j].Score {
			return allPaths[i].Score > allPaths[j].Score
		}
		// Secondary: PathID ascending (deterministic tiebreaker)
		return pathIDLess(allPaths[i].PathID, allPaths[j].PathID)
	})

	return allPaths
}

// sortPathsForExit sorts paths for a given exit by score descending (deterministic)
func (pc *PathCacheImpl) sortPathsForExit(exitID NodeID) {
	paths := pc.paths[exitID]
	sort.Slice(paths, func(i, j int) bool {
		// Primary: score descending
		if paths[i].Score != paths[j].Score {
			return paths[i].Score > paths[j].Score
		}
		// Secondary: PathID ascending (deterministic tiebreaker)
		return pathIDLess(paths[i].PathID, paths[j].PathID)
	})
}

// pathIDLess compares two PathIDs lexicographically
func pathIDLess(a, b PathID) bool {
	for i := 0; i < len(a); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false // Equal
}

// ErrPathNotFound is returned when path is not found
var ErrPathNotFound = &PathCacheError{"path not found"}

// PathCacheError represents a path cache error
type PathCacheError struct {
	msg string
}

func (e *PathCacheError) Error() string {
	return e.msg
}
