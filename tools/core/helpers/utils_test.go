package helpers

import "testing"

func TestValidateGenesisMinBaseFee(t *testing.T) {
	tests := []struct {
		name    string
		genesis string
		wantErr bool
	}{
		{"positive", `{"config":{"feeConfig":{"gasLimit":15000000,"minBaseFee":25000000000}}}`, false},
		{"absent feeConfig uses defaults", `{"config":{"chainId":1}}`, false},
		{"zero", `{"config":{"feeConfig":{"gasLimit":15000000,"minBaseFee":0}}}`, true},
		{"negative", `{"config":{"feeConfig":{"minBaseFee":-1}}}`, true},
		{"missing in feeConfig", `{"config":{"feeConfig":{"gasLimit":15000000}}}`, true},
		{"null", `{"config":{"feeConfig":{"minBaseFee":null}}}`, true},
		{"zero in feeManager initialFeeConfig", `{"config":{"feeConfig":{"minBaseFee":1},"feeManagerConfig":{"blockTimestamp":0,"initialFeeConfig":{"minBaseFee":0}}}}`, true},
		{"missing config", `{"alloc":{}}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateGenesisMinBaseFee([]byte(tt.genesis))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
