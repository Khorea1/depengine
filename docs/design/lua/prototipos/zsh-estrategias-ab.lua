-- Sião (revisor assistido por IA). Experimento da PR #189, não API.
-- lua docs/design/lua/prototipos/zsh-estrategias-ab.lua
-- Só compara autoria: sem rede, instalação, descoberta ou resolução de CC.
local function named()
    return {
        name = "zsh",
        strategies = { "native", "from_source" },
        from_source = {
            asset = "zsh-{version}.tar.xz",
            requires = { "make" },
        },
    }
end

local function records()
    return {
        name = "zsh",
        strategies = {
            { method = "native" },
            { method = "from_source", asset = "zsh-{version}.tar.xz", requires = { "make" } },
        },
    }
end

local function dense_length(list)
    local count, last = 0, 0
    for index in pairs(list) do
        assert(type(index) == "number" and index >= 1 and index % 1 == 0,
            "strategies: esperado índice inteiro positivo")
        count, last = count + 1, math.max(last, index)
    end
    if count ~= last then
        for index = 1, count + 1 do
            if rawget(list, index) == nil then
                error(("strategies[%d] ausente; há registro no índice %d"):format(index, last))
            end
        end
    end
    return count
end

-- Projeção pequena, não é o plano do Depengine.
local function project(doc, keyed)
    local out = { name = doc.name }
    for index = 1, dense_length(doc.strategies) do
        local entry = doc.strategies[index]
        local method, body
        if keyed then method, body = entry, doc[entry]
        else method, body = entry.method, entry end
        out[index] = { method = method, asset = body and body.asset, requires = body and body.requires }
    end
    return out
end

local function same(a, b)
    if type(a) ~= "table" or type(b) ~= "table" then return a == b end
    for k, v in pairs(a) do if not same(v, b[k]) then return false end end
    for k in pairs(b) do if a[k] == nil then return false end end
    return true
end

local a, b = named(), records()
assert(same(project(a, true), project(b, false)), "as duas autorias devem concordar")

a.from_source.requires[2], b.strategies[2].requires[2] = "pkg-config", "pkg-config"
local expected = {
    name = "zsh",
    { method = "native" },
    { method = "from_source", asset = "zsh-{version}.tar.xz", requires = { "make", "pkg-config" } },
}
assert(same(project(a, true), expected) and same(project(b, false), expected),
    "a edição de requisito deve mudar só o build")

a.strategies[2], a.from_source, b.strategies[2] = nil, nil, nil
expected[2] = nil
assert(same(project(a, true), expected) and same(project(b, false), expected),
    "retirar a compilação deve manter a estratégia nativa intacta")

-- A tabela pronta não contém dois corpos para a mesma chave. A ordem das
-- atribuições repetidas no literal não é especificada (manual Lua, §3.4.9).
local keyed_duplicate = {
    from_source = { asset = "zsh-{version}.tar.xz" },
    from_source = { asset = "zsh-{version}.tar.gz" },
}
local visible = 0
for _ in pairs(keyed_duplicate) do visible = visible + 1 end
assert(visible == 1, "o validador da tabela não pode recuperar o segundo corpo")

local ordered_duplicate = records()
ordered_duplicate.strategies[3] = { method = "from_source", asset = "zsh-{version}.tar.gz" }
local projected = project(ordered_duplicate, false)
assert(projected[2].method == "from_source" and projected[3].method == "from_source"
    and projected[2].asset == "zsh-{version}.tar.xz" and projected[3].asset == "zsh-{version}.tar.gz",
    "os dois candidatos devem chegar ao validador em ordem")
-- Visibilidade não decide se ambos são aplicáveis ou podem coexistir.

ordered_duplicate.strategies[2] = nil
local ok, diagnostic = pcall(project, ordered_duplicate, false)
assert(not ok and tostring(diagnostic):find("strategies[2] ausente; há registro no índice 3", 1, true),
    "lacuna deve ser diagnosticada; não perder o terceiro registro")

print("Zsh A/B: 6 verificações de autoria passaram (" .. _VERSION .. ")")
