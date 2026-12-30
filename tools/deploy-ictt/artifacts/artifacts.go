package artifacts

import _ "embed"

//go:embed contracts_FixedSupplyToken_sol_FixedSupplyToken.abi
var TokenABI string

//go:embed contracts_FixedSupplyToken_sol_FixedSupplyToken.bin
var TokenBin string
