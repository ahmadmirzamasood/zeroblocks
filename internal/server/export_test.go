package server

import "github.com/ahmadmirzamasood/zeroblocks/internal/db"

// TestStore exposes the store to external tests.
func (s *Server) TestStore() db.Store { return s.store }
