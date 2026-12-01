# Create blockchain within a subnet

CLI tool to create an Avalanche chain on Fuji or Mainnet.

## Prerequisites

1. **Funded P-Chain Address**: You need a P-Chain address with AVAX
    - This tool assumes wallet is stored in platform-cli keystore.
2. **Existence of subnet+**

## Functionality
1. **Create blockchain within subnet+**

## Build

go build -o create-chain .

## Usage
export PLATFORM_CLI_KEY_PASSWORD=[WALLET_PASSWORD]

Note:  by default, wallet stored in platform-cli keystore.  This wallet is password protected.

ubuntu@ip-10-8-3-214: /tbcasoft/avalanche-deploy-with-my-notes/tools/create-chain$ ./create-chain -network=fuji \ 
-key-name=my-l1-key-admin-created-from-platform-cli \
-subnetidstr="2MGNFLqeLP9EgHvLT2hfdKSvkLFwnGa1o7cDXPPcQQ88CB9C1v" \
-chain-name="vdnL1a" \
-rpcurl=http://18.219.181.165:9650 \
-genesis-file="/home/ubuntu/tbcasoft/vdnL1a-chain-metadata/genesis.json" \
-output-file="create-chain"

Note:  the genesis `config.feeConfig.minBaseFee` (and `config.feeManagerConfig.initialFeeConfig.minBaseFee`, if set) must be greater than 0. A value of 0 is rejected because Subnet-EVM cannot build blocks with a zero base fee (`invalid base fee: 0`), and genesis cannot be changed after the chain is created. Omitting `feeConfig` entirely uses the Subnet-EVM defaults.

## Post Steps
1. **Setup validators+**