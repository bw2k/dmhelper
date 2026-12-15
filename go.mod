module github.com/bw2k/dmhelper

go 1.21

require (
	dm v0.0.0
	gorm.io/gorm v1.31.2
)

require (
	github.com/golang/snappy v1.0.0 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	golang.org/x/text v0.20.0 // indirect
)

replace dm => ./third_party/dm
