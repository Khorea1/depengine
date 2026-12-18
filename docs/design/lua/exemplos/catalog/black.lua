local function package(method)
  return { method = method, when = { is_android = false } }
end

return {
  name = "black",
  strategies = { package("pipx"), package("uv") },
}
