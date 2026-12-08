package main

import (
	_ "embed"
	"fmt"
	"log"

	"github.com/ava-labs/avalanchego/ids"
	home "github.com/ava-labs/icm-contracts/abi-bindings/go/ictt/TokenHome/ERC20TokenHome"
	"github.com/ava-labs/libevm/common"
	"github.com/ava-labs/subnet-evm/accounts/abi/bind"
	"github.com/ava-labs/subnet-evm/ethclient"
)

const (
	FUJI_RPC_ENDPOINT            = "http://18.219.181.165:9650/ext/bc/C/rpc"
	L1_CHAIN_ID                  = "2hcLrn5S2zRWU56ddAJhzYy5DFopEhKsK3p1JgSWG3pYiyjDYT"
	ERC20TokenHomeDeployedAddr   = "0xaAb57269e53E30f57d721BEc2b85A2BaBA0B8d3C" //address om fuji
	ERC20TokenRemoteDeployedAddr = "0x85a1683FcDaDBabe52787e17fF498AD43A67BDA2" //address on your L1
)

func main() {
	l1ID, err := ids.FromString(L1_CHAIN_ID)
	if err != nil {
		log.Fatal(err)
	}

	client, err := ethclient.Dial(FUJI_RPC_ENDPOINT)
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	homeContractHandle, err := home.NewERC20TokenHome(
		common.HexToAddress(ERC20TokenHomeDeployedAddr),
		client,
	)
	if err != nil {
		log.Fatal(err)
	}
	settings, err := homeContractHandle.GetRemoteTokenTransferrerSettings(
		&bind.CallOpts{},
		[32]byte(l1ID),
		common.HexToAddress(ERC20TokenRemoteDeployedAddr),
	)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("TokenHome smart contract on fuji registered our TokenRemote smart contract:", settings.Registered)
}
