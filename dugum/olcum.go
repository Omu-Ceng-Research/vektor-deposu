package dugum

// AcOlcumDeposu, her kayıtta fsync YAPMAYAN bir DiskDepo açmaktadır. Yalnızca T5 için
// hızlı yükleme ve M2 ölçümü içindir (cmd/disk-olcum). Düğüm (cmd/dugum) bunu
// kullanmamaktadır; fsync'siz bir kayıt için "OK" denemez. Kapat yine fsync yapmaktadır.
func AcOlcumDeposu(klasor string) (*DiskDepo, error) {
	d, err := AcDiskDepo(klasor)
	if err != nil {
		return nil, err
	}
	d.fsyncYok = true
	return d, nil
}
