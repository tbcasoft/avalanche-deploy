const fs = require("node:fs");
const solc = require("solc");

const source = "contracts/FixedSupplyToken.sol";
const input = {
  language: "Solidity",
  sources: { [source]: { content: fs.readFileSync(source, "utf8") } },
  settings: {
    evmVersion: "shanghai",
    optimizer: { enabled: true, runs: 200 },
    outputSelection: { "*": { "*": ["abi", "evm.bytecode.object"] } },
  },
};
const output = JSON.parse(solc.compile(JSON.stringify(input), {
  import: (path) => {
    try {
      return { contents: fs.readFileSync(`node_modules/${path}`, "utf8") };
    } catch (error) {
      return { error: error.message };
    }
  },
}));
for (const error of output.errors || []) {
  console.error(error.formattedMessage);
}
if ((output.errors || []).some((error) => error.severity === "error")) {
  process.exit(1);
}
const token = output.contracts[source].FixedSupplyToken;
fs.mkdirSync("artifacts", { recursive: true });
fs.writeFileSync("artifacts/contracts_FixedSupplyToken_sol_FixedSupplyToken.abi", JSON.stringify(token.abi));
fs.writeFileSync("artifacts/contracts_FixedSupplyToken_sol_FixedSupplyToken.bin", token.evm.bytecode.object);
