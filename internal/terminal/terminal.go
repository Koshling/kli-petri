package terminal

type Session struct {
	Keys  <-chan rune
	close func() error
	size  func() (int, int, error)
}

func (s *Session) Size() (int, int, error) { return s.size() }
func (s *Session) Close() error {
	if s.close == nil {
		return nil
	}
	f := s.close
	s.close = nil
	return f()
}
