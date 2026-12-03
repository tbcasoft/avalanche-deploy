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
6. **Next step is to deploy the Validator Manager smart contracts, see README of initiliaze-validator-manager for instructions**

Note:  by default, wallet stored in platform-cli keystore.  This wallet is password protected.

Note:  0xfacade0000000000000000000000000000000000 is out-of-box address to which Validator Manager Proxy will be deployed.  It will be use as part of conversion.

Note:  rpcurl must use the P-Chain endpoint for the network where this subnet was created—not the new L1’s /ext/bc/<blockchainID>/rpc endpoint.

export PLATFORM_CLI_KEY_PASSWORD=[YOUR_PASSWORD]
ubuntu@ip-10-8-3-214:/data/tbcasoft/avalanche-deploy/tools/convert-subnet-to-l1$ ./convert-subnet-to-l1 \
--network="fuji" \
--subnetidstr=[E.G. "2MGNFLqeLP9EgHvLT2hfdKSvkLFwnGa1o7cDXPPcQQ88CB9C1v"] \
--chainidstr="2VsBtoGoe5fz6kG78TMYGPgMFhsk6e7jbktsDpvkSJzVDSgZYR" \
--key-name="my-l1-key-admin-created-from-platform-cli" \
--rpcurl="RPC node pointing to the P-chain, not the L1 blockchain such as your validator endpoint:  http://18.219.181.165:9650" \
--validators=[host:9650.  Format is host:port.  The port is NOT the stakingn port (9651), use the api / http port 9650.  And don't include the protocol http and https] \
--genesis-proxy-address="0xfacade0000000000000000000000000000000000" \
--contracts-path="/data/tbcasoft/icm-services" \
--output-file="convert-subnet-to-l1"