package library

func UseTrash(s *Service, trash func(string) (string, error)) { s.trash = trash }
