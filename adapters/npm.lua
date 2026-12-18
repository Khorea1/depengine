-- Pure adapter API 1. The host owns the runner and the verified plan.
local req = ...
if req.phase == "describe" then
  return { api = 1, kind = "npm" }
end

if req.phase == "resolve" then
  if req.locked ~= "" then
    return { version = req.locked }
  end
  return { version = req.version }
end

if req.phase == "probe" then
  -- A filtered npm ls can fail with a bare name even on an empty prefix.
  return { argv = { "npm", "ls", "-g", "--depth=0", "--json" } }
end

if req.phase == "observe" then
  if req.found and req.success then
    if req.version == "" then return { presence = "unknown" } end
    return { presence = "present" }
  end
  if not req.found and (req.success or req.missing) then
    return { presence = "absent" }
  end
  return { presence = "broken" }
end

if req.phase == "install" then
  local spec = req.pkg
  if req.version ~= "" then spec = spec .. "@" .. req.version end
  local allowed = "--allow-scripts=" .. req.inventory
  if req.registry ~= "" then
    return { argv = { "npm", "install", "-g", spec, "--registry", req.registry, allowed } }
  end
  return { argv = { "npm", "install", "-g", spec, allowed } }
end

if req.phase == "remove" then
  return { argv = { "npm", "uninstall", "-g", req.inventory } }
end
