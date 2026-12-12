module github.com/gitze/techo5-squeezelite

go 1.27.0

replace github.com/HuskerMinion/techo5/echod => ./third_party/echod

require (
	github.com/HuskerMinion/techo5/echod v0.0.0-00010101000000-000000000000
	golang.org/x/sys v0.51.0
)
