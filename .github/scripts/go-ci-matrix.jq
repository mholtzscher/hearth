# Unknown module kinds require an explicit ownership choice.
def shard:
  rtrimstr("/...") |
  if . == "." or . == "./sdk" or . == "./internal/process" then "core"
  elif test("^\\./adapters/[^/]+$") then "adapters"
  elif . == "./simulator" then "simulator"
  elif startswith("./tests/") then "journeys"
  else error("Assign workspace module " + . + " to a CI shard")
  end;

{include: ([{shard: "workspace", packages: ""}] +
  ([., inputs] | group_by(shard) |
   map({shard: (first | shard), packages: join(" ")})))}
