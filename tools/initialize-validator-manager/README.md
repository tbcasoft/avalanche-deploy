## Prerequisites
1.  **Subnet converted to a L1**
2.  **Validator Manager proxy was deployed in step 1 to the blockchain at address 0xfacade0000000000000000000000000000000000**
3.  **Note:  Treatment of validators as part of "converting the subnet to l1" and initialize-validator-manager**They affect two different layers of the L1, so they aren’t redundant:
   - During subnet-to-L1 conversion, the validators are included in a P-Chain transaction. That establishes the L1’s initial validator set at the network level, including each validator’s node ID, proof of possession, weight, and initial AVAX balance.
   - In ../initialize-validator-manager, validators are initialized in the EVM ValidatorManager contract. The tool deploys the implementation, upgrades the proxy, initializes its settings, and submits a signed Warp message that links the contract’s validator set to the P-Chain conversion.

## Functionality
1. **This utility sets up the L1 smart contracts that manage validators after conversion**
   - It deploys the ValidatorManager implementation and upgrades the genesis proxy to use it.
   - Initializes settings such as the subnet ID and validator churn limits.
   - max-churn-percent** set this to 50 (50%) or 100 (100%) at launch. Setting it to 50% allows you to add a 3rd equal-weight validator immediately without hitting the cap. 
   - Setting it to 100% completely removes churn friction while you are bootstrapping your initial cluster.
     - **HOWEVER**, the ValidatorManager smart contract hardcodes an upper cap (MAXIMUM_CHURN_PERCENTAGE_LIMIT) of 20 (20%),so passing 100 triggers an InvalidMaximumChurnPercentage(100) revert during initialization.!**
   - churn-period** period you need to wait before adding validator if you hit the max churn percentage.  Recommend 3600 (1 hour) as you only have to wait 60 minutes before adding the next one.
2. **For the default PoA configuration, deploys a PoAManager and transfers manager ownership to it.**
3. **Collects the initial validators’ details, obtains a signed Warp message for the conversion, and calls initializeValidatorSet on the proxy.**

export PLATFORM_CLI_KEY_PASSWORD=[YOUR_PASSWORD]

ubuntu@ip-10-8-3-214:/data/tbcasoft/avalanche-deploy/tools/initialize-validator-manager/initialize-validator-manager$ ./initialize-validator-manager \
--rpc-url="L1 chain RPC URL (required)"), it is your validator.  http://77.113.90.154:9650/ext/bc/2VsBtoGoe5fz6kG78TMYGPgMFhsk6e7jbktsDpvkSJzVDSgZYR/rpc" \
--proxy-address="0xfacade0000000000000000000000000000000000" \
--subnet-id={{ subnet_id }} \
--chain-id={{ chain_id }} \
--conversion-tx={{ conversion_tx }} \
--manager-type="poa" \
--network="fuji" \
--validator-ips={{ validator_ips  NOTE: it appends port 9650 }} \
--churn-period=100 \
--max-churn-percent=20 \
--contracts-path="/data/tbcasoft/icm-services" \
--local-sig-agg=true \
--sig-agg-url="http://18.227.100.19:8090" \
--private-key-file="/data/tbcasoft/my-l1-key-admin-created-from-platform-cli.metadata/my-l1-key-admin-created-from-platform-cli.key" \
--json
