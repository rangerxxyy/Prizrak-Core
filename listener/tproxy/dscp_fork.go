package tproxy

func GetDSCP(oob []byte) (uint8, error) {
	return getDSCP(oob)
}
