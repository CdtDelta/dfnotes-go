package ioc

type IOCType string

const (
	IOCTypeIPv4        IOCType = "ipv4"
	IOCTypeIPv6        IOCType = "ipv6"
	IOCTypeDomain      IOCType = "domain"
	IOCTypeURL         IOCType = "url"
	IOCTypeEmail       IOCType = "email"
	IOCTypeMD5         IOCType = "md5"
	IOCTypeSHA1        IOCType = "sha1"
	IOCTypeSHA256      IOCType = "sha256"
	IOCTypeFilePath    IOCType = "file_path"
	IOCTypeFile        IOCType = "file"
	IOCTypeRegistryKey IOCType = "registry_key"
	IOCTypeCVE         IOCType = "cve"
	// IOCTypeUserAgent is never detected automatically: a User-Agent string
	// is free text. It is assigned by hand, then matched exactly in later
	// notes like any other known indicator.
	IOCTypeUserAgent IOCType = "user_agent"
)

type IOCStatus string

const (
	IOCStatusDetected      IOCStatus = "detected"
	IOCStatusConfirmed     IOCStatus = "confirmed"
	IOCStatusFalsePositive IOCStatus = "false_positive"
	IOCStatusPromoted      IOCStatus = "promoted"
)

const (
	DetectionMethodAuto   = "auto"
	DetectionMethodManual = "manual"
)

type IOCMatch struct {
	Type  IOCType
	Value string
}
