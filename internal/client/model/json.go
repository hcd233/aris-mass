package model

import (
	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func sonicUnmarshal(data []byte, dst any) error {
	if err := sonic.Unmarshal(data, dst); err != nil {
		return ierr.New(ierr.ErrDTOUnmarshal, i18n.Text(decodeConfigFileEN, decodeConfigFileZH))
	}
	return nil
}

func sonicMarshal(v any) ([]byte, error) {
	data, err := sonic.Marshal(v)
	if err != nil {
		return nil, ierr.New(ierr.ErrDTOMarshal, i18n.Text(encodeConfigFileEN, encodeConfigFileZH))
	}
	return data, nil
}
