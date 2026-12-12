package app

import (
	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/out"
)

func outCopy(from, to domain.Location, path string, s *Service, replace bool, expect []byte, prog *progress) out.CopyRequest {
	return out.CopyRequest{
		From: from, To: to, Path: path,
		NewHash:  s.hash.New,
		Expect:   expect,
		Replace:  replace,
		Progress: prog.stream(),
	}
}
