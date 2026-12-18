-- Seleção do projeto. A origem de fd está no manifesto e a de black no catálogo.
return {
  schema_version = 1,
  tools = {
    "fd",
    { name = "black", dependency_only = true },
    {
      name = "shfmt",
      strategies = { { method = "go", pkg = "mvdan.cc/sh/v3/cmd/shfmt" } },
    },
    {
      name = "dev", group = true,
      requires = { "fd", "shfmt" },
      optional_requires = { "black" },
    },
  },
}
