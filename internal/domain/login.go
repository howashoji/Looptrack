package domain

import "regexp"

// loginRe は利用者のログイン名の形（Web の管理画面と setup の問いで同じ）。
var loginRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidLogin は s がログイン名として使える形かを返す。
func ValidLogin(s string) bool { return loginRe.MatchString(s) }
