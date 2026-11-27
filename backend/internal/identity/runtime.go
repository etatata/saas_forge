package identity

func (s *Service) HasMailSender() bool { return s.cfg.Sender != nil || s.cfg.SenderRegistry != nil }
