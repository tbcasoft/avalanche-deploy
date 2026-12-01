# Convert subnet to L1

CLI tool to convert a subnet to an L1 on Fuji or Mainnet.

## Prerequisites

1. **Funded P-Chain Address**: You need a P-Chain address with AVAX
    - This tool assummed wallet is stored in platform-cli keystore.
2. **Existence of subnet+**
3. **Existence of chain**
4. **Active validators**

## Functionality
See e2e-l1.sh for the flow.  The important note is the flow is dependent on the arguments passed.  If not passed correctly, the deployment flow iw wrong.

## Step 1
1. **Create Subnet**
2. **Create Chain+**
3. **Create Validator(s)**
4. **You need to manually launch and configure each validator to track subnet and validate blockchain**
5. **Convert subnet to L1**

Note:  by default, wallet stored in platform-cli keystore.  This wallet is password protected.

Note:  0xfacade0000000000000000000000000000000000 is out-of-box address to which Validator Manager Proxy will be deployed.  It will be use as part of conversion.

Note:  rpcurl must use the P-Chain endpoint for the network where this subnet was created—not the new L1’s /ext/bc/<blockchainID>/rpc endpoint.

export PLATFORM_CLI_KEY_PASSWORD=[YOUR_PASSWORD]
ubuntu@ip-10-8-3-214:/data/tbcasoft/avalanche-deploy/tools/convert-subnet-to-l1$ ./convert-subnet-to-l1 \
--network="fuji" \
--subnetidstr=[E.G. 2MGNFLqeLP9EgHvLT2hfdKSvkLFwnGa1o7cDXPPcQQ88CB9C1v] \
--chainidstr="2VsBtoGoe5fz6kG78TMYGPgMFhsk6e7jbktsDpvkSJzVDSgZYR" \
--key-name="my-l1-key-admin-created-from-platform-cli" \
--rpcurl="RPC node pointing to the P-chain, not a validator endpoint:  http://18.219.181.165:9650" \
--validators=[host:9650.  Format is host:port.  The port is NOT the stakingn port (9651), use the api / http port 9650.  And don't include the protocol http and https] \
--genesis-proxy-address="0xfacade0000000000000000000000000000000000" \
--contracts-path="/home/ubuntu/tbcasoft/icm-services" \
--remaining-balance-owners="P-fuji1..." \
--remaining-balance-owner-threshold=1 \
--deactivation-owners="P-fuji1..." \
--deactivation-owner-threshold=1 \
--output-file="convert-subnet-to-l1"

Note:  `--remaining-balance-owners` and `--deactivation-owners` take comma-separated P-Chain addresses for the target network. They set who can reclaim each validator's leftover P-Chain balance and who can deactivate the validator directly on the P-Chain. If omitted, they default to the wallet's P-Chain address. Thresholds must be between 1 and the number of addresses. Empty owners are not allowed: they leave the balance unrecoverable and let anyone deactivate the validator.

Note:  this tool does not read the genesis. The chain's genesis must have `feeConfig.minBaseFee` > 0 (`create-chain` and `create-l1` enforce this); with 0, validators fail to build blocks with `invalid base fee: 0` and the chain stays at height 0.

## Prerequisites
1**Subnet converted to a L1**
2**Validator Manager proxy was deployed in step 1 to the blockchain at address 0xfacade0000000000000000000000000000000000**
3.**Note:  Treatment of validators as part of "converting the subnet to l1" and initialize-validator-manager**They affect two different layers of the L1, so they aren’t redundant:
   - During subnet-to-L1 conversion, the validators are included in a P-Chain transaction. That establishes the L1’s initial validator set at the network level, including each validator’s node ID, proof of possession, weight, and initial AVAX balance.
   - In ../initialize-validator-manager, validators are initialized in the EVM ValidatorManager contract. The tool deploys the implementation, upgrades the proxy, initializes its settings, and submits a signed Warp message that links the contract’s validator set to the P-Chain conversion.

## Step 2
1. **Execute tools/initialize-validator-manager/initialize-validator-manager**
2. **This utility sets up the L1 smart contracts that manage validators after conversion**
   - It deploys the ValidatorManager implementation and upgrades the genesis proxy to use it.
   - Initializes settings such as the subnet ID and validator churn limits.
   - max-churn-percent** set this to 50 (50%) or 100 (100%) at launch. Setting it to 50% allows you to add a 3rd equal-weight validator immediately without hitting the cap. Setting it to 100% completely removes churn friction while you are bootstrapping your initial cluster. 
   - churn-period** period you need to wait before adding validator if you hit the max churn percentage.  Recommend 3600 (1 hour) as you only have to wait 60 minutes before adding the next one.
3. **For the default PoA configuration, deploys a PoAManager and transfers manager ownership to it.**
4. **Collects the initial validators’ details, obtains a signed Warp message for the conversion, and calls initializeValidatorSet on the proxy.**

export PLATFORM_CLI_KEY_PASSWORD=[YOUR_PASSWORD]

ubuntu@ip-10-8-3-214:/data/tbcasoft/avalanche-deploy/tools/initialize-validator-manager/initialize-validator-manager$ ./initialize-validator-manager \
--rpc-url="L1 chain RPC URL (required)"), it is your validator.  http://77.113.90.154:9650/ext/bc/2VsBtoGoe5fz6kG78TMYGPgMFhsk6e7jbktsDpvkSJzVDSgZYR/rpc" \
--proxy-address="0xfacade0000000000000000000000000000000000" \
--subnet-id={{ subnet_id }} \
--chain-id={{ chain_id }} \
--conversion-tx={{ conversion_tx }} \
--manager-type="poa" \
--network="fuji" \
--validator-ips={{ validator_ips:  NOTE: it appends port 9650 }} \
--churn-period=100 \
--max-churn-percent=100 \
--contracts-path="/home/ubuntu/tbcasoft/icm-services" \
--local-sig-agg=true \
--sig-agg-url="http://18.227.100.19:8090" \
--private-key-file="/data/tbcasoft/vdnL1a-chain-metadata/my-l1-key-admin-created-from-platform-cli.private.key" \
--json
