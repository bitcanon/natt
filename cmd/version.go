package cmd

import (
	"regexp"
	"strconv"
)

var calendarVersionPattern = regexp.MustCompile(`^[0-9]{2}\.(0[1-9]|1[0-2])\.[1-9][0-9]*$`)
var buildNumberPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

func validCalendarVersion(version string) bool {
	return calendarVersionPattern.MatchString(version)
}

func validBuildNumber(build string) bool {
	if !buildNumberPattern.MatchString(build) {
		return false
	}
	_, err := strconv.ParseUint(build, 10, 31)
	return err == nil
}
