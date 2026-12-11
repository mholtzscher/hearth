# Emit one row per adapter; Core and cross-product jobs also test their
# supporting modules. Unknown module kinds require an explicit ownership choice.
def shard:
  if . == "." or . == "./sdk" or . == "./internal/process" then "core"
  elif test("^\\./adapters/[^/]+$") then ltrimstr("./")
  elif . == "./simulator" then "simulator"
  elif startswith("./tests/") then "journeys"
  else error("Assign workspace module " + . + " to a CI shard")
  end;

{include: ([{shard: "workspace", packages: ""}] +
  ([.Use[].DiskPath | select(. != "./tests/agenteval")] | group_by(shard) |
   map({shard: (first | shard), packages: (map(. + "/...") | join(" "))})))}
