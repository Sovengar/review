package review

import (
	"fmt"

	"reviewcli.dev/review/internal/openapi"
	"reviewcli.dev/review/internal/wire"
)

// apiContracts discovers OpenAPI/Swagger specs in the reviewed diff and
// classifies their contract changes. No spec means no entry, no error and no
// UI noise.
func (s *Service) apiContracts(files []wire.FileDiff, refs wire.Refs) []wire.APIContract {
	var out []wire.APIContract
	for _, f := range files {
		if f.Binary || f.TooLarge {
			continue
		}
		if c, ok := s.apiContractFor(f.Path, refs); ok {
			out = append(out, c)
		}
	}
	return out
}

// apiContractFor returns the contract of one changed path. The second result
// is false when the path is not a spec at all.
func (s *Service) apiContractFor(path string, refs wire.Refs) (wire.APIContract, bool) {
	key := refs.From + "\x00" + refs.To + "\x00" + path
	s.apiMu.Lock()
	cached, hit := s.apiCache[key]
	s.apiMu.Unlock()
	if hit {
		return cached, true
	}

	oldData, err := s.readAt(refs.From, path)
	if err != nil {
		return s.cacheContract(key, wire.APIContract{
			Path: path,
			Err:  fmt.Sprintf("cannot read %s at %s: %v", path, refs.From, err),
		}), true
	}
	newData, err := s.readAt(refs.To, path)
	if err != nil {
		return s.cacheContract(key, wire.APIContract{
			Path: path,
			Err:  fmt.Sprintf("cannot read %s at %s: %v", path, refs.To, err),
		}), true
	}

	named := openapi.IsSpecPath(path)
	sniffed := openapi.Sniff(oldData) || openapi.Sniff(newData)
	if !named && !sniffed {
		return wire.APIContract{}, false
	}
	return s.cacheContract(key, openapi.Compare(path, oldData, newData)), true
}

func (s *Service) cacheContract(key string, c wire.APIContract) wire.APIContract {
	s.apiMu.Lock()
	if s.apiCache == nil {
		s.apiCache = make(map[string]wire.APIContract)
	}
	s.apiCache[key] = c
	s.apiMu.Unlock()
	return c
}

// readAt returns the blob at ref, or nil when the path does not exist there.
func (s *Service) readAt(ref, path string) ([]byte, error) {
	if ref == "" || !s.Repo.PathExists(ref, path) {
		return nil, nil
	}
	return s.Repo.ReadBlob(ref, path)
}

// APIContracts is the headless contract report for one scope. It never fails
// on a bad spec: a bad spec is one error entry, not a failed review.
func (s *Service) APIContracts(scope string) (wire.APIReport, error) {
	refs, err := s.Snapshots.ResolveScopeSpec(s.withTurnStart(ScopeOf(scope)))
	if err != nil {
		return wire.APIReport{}, err
	}
	files, err := s.Repo.DiffFiles(refs.From, refs.To)
	if err != nil {
		return wire.APIReport{}, err
	}
	contracts := s.apiContracts(files, refs)
	if contracts == nil {
		contracts = []wire.APIContract{}
	}
	return wire.APIReport{Scope: scope, Refs: refs, Contracts: contracts}, nil
}
