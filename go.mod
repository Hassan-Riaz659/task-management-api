module github.com/hassanterhana/task-management-api

go 1.24

// The replace directives below pin several transitive dependencies that
// are normally fetched through a "vanity import" redirect (golang.org/x/*,
// gorm.io/*, go.uber.org/*, gopkg.in/*, google.golang.org/*) directly to
// their canonical GitHub source repositories instead. This is the standard
// workaround used in network environments where only github.com (and not
// the redirect domains themselves) is reachable — e.g. restricted CI
// runners or corporate proxies — and does not change dependency behavior,
// since these ARE the exact repositories the vanity domains redirect to.
// On a machine with unrestricted internet access these lines are not
// required and can be safely removed with `go mod tidy`.
replace golang.org/x/net => github.com/golang/net v0.25.0

replace golang.org/x/crypto => github.com/golang/crypto v0.23.0

replace golang.org/x/sys => github.com/golang/sys v0.20.0

replace golang.org/x/text => github.com/golang/text v0.15.0

replace golang.org/x/arch => github.com/golang/arch v0.8.0

replace gopkg.in/yaml.v3 => github.com/go-yaml/yaml/v3 v3.0.1

replace gopkg.in/check.v1 => github.com/go-check/check v0.0.0-20200902074654-038fdea0a05b

replace google.golang.org/protobuf => github.com/protocolbuffers/protobuf-go v1.34.1

replace gorm.io/gorm => github.com/go-gorm/gorm v1.25.10

replace gorm.io/driver/postgres => github.com/go-gorm/postgres v1.5.9

replace golang.org/x/sync => github.com/golang/sync v0.1.0

replace go.uber.org/zap => github.com/uber-go/zap v1.27.0

replace go.uber.org/multierr => github.com/uber-go/multierr v1.11.0

require (
	github.com/gin-gonic/gin v1.10.0
	github.com/go-playground/validator/v10 v10.20.0
	github.com/golang-jwt/jwt/v5 v5.3.1
	github.com/google/uuid v1.6.0
	github.com/jackc/pgx/v5 v5.5.5
	github.com/joho/godotenv v1.5.1
	github.com/stretchr/testify v1.11.1
	go.uber.org/zap v1.27.0
	golang.org/x/crypto v0.23.0
	golang.org/x/time v0.5.0
	gorm.io/driver/postgres v1.5.9
	gorm.io/gorm v1.25.10
)

require (
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/gabriel-vasile/mimetype v1.4.3 // indirect
	github.com/gin-contrib/sse v0.1.0 // indirect
	github.com/go-playground/locales v0.14.1 // indirect
	github.com/go-playground/universal-translator v0.18.1 // indirect
	github.com/goccy/go-json v0.10.2 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20221227161230-091c0ba34f0a // indirect
	github.com/jackc/puddle/v2 v2.2.1 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/json-iterator/go v1.1.12 // indirect
	github.com/leodido/go-urn v1.4.0 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/modern-go/concurrent v0.0.0-20180306012644-bacd9c7ef1dd // indirect
	github.com/modern-go/reflect2 v1.0.2 // indirect
	github.com/pelletier/go-toml/v2 v2.2.2 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	github.com/ugorji/go/codec v1.2.12 // indirect
	go.uber.org/multierr v1.10.0 // indirect
	golang.org/x/net v0.25.0 // indirect
	golang.org/x/sync v0.1.0 // indirect
	golang.org/x/sys v0.20.0 // indirect
	golang.org/x/text v0.15.0 // indirect
	google.golang.org/protobuf v1.34.1 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace golang.org/x/time => github.com/golang/time v0.5.0
