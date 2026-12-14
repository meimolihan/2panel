package service

import "os/user"

// Windows has no /etc/passwd. Return the current account so the task-user
// selector remains usable without claiming a POSIX account database exists.
func parsePasswd() ([]passwdEntry, error) {
	cur, err := user.Current()
	if err != nil {
		return nil, err
	}
	return []passwdEntry{{Name: cur.Username, GID: "0"}}, nil
}

func parseGroup() ([]groupEntry, error) {
	return nil, nil
}
