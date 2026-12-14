-- Sião (revisor assistido por IA). Experimento da PR #189, não API.
-- Executar na raiz do repo: lua docs/design/lua/prototipos/conectivos-ab.lua
-- Sem I/O de fatos, planner, resolução ou normalização de aliases.
local UNKNOWN = "indeterminado"

local predicate = {}

local function atom(name)
    return setmetatable({ op = "fact", name = name }, predicate)
end

-- Hipótese local: validar a autoria antes de construir a árvore.
local function node(op, spelling)
    return function(...)
        local count = select("#", ...)
        if op == "not" and count ~= 1 then
            error(spelling .. ": esperado exatamente um predicado", 2)
        elseif count == 0 then
            error(spelling .. ": esperado ao menos um predicado", 2)
        end
        for index = 1, count do
            if getmetatable((select(index, ...))) ~= predicate then
                error(("%s: argumento %d não é um predicado"):format(spelling, index), 2)
            end
        end
        return setmetatable({ op = op, ... }, predicate)
    end
end

local A = { all = node("and", "all"), any = node("or", "any"), negate = node("not", "negate") }
local B = { AND = node("and", "AND"), OR = node("or", "OR"), NOT = node("not", "NOT") }

local function evaluate(expr, facts)
    local op = expr.op
    if op == "fact" then
        local value = facts[expr.name]
        if value == nil then return UNKNOWN end
        return value
    elseif op == "not" then
        local value = evaluate(expr[1], facts)
        if value == UNKNOWN then return UNKNOWN end
        return not value
    end
    assert(op == "and" or op == "or", "conectivo inesperado")
    local stop = op == "or"
    local unknown = false
    for _, child in ipairs(expr) do
        local value = evaluate(child, facts)
        if value == stop then return stop end
        if value == UNKNOWN then unknown = true end
    end
    if unknown then return UNKNOWN end
    return not stop
end

local unix, android, openwrt = atom("unix"), atom("android"), atom("openwrt")
local cpu = { x86_64 = atom("x86_64"), aarch64 = atom("aarch64") }

local function go_a(c) return c.all(unix, c.any(cpu.x86_64, cpu.aarch64)) end
local function go_b(c) return c.AND(unix, c.OR(cpu.x86_64, cpu.aarch64)) end
local function nsxiv_a(c) return c.all(unix, c.negate(android), c.negate(openwrt)) end
local function nsxiv_b(c) return c.AND(unix, c.NOT(android), c.NOT(openwrt)) end

-- nil significa fato sem valor; false significa predicado conhecido como falso.
-- arm64 fica de fora até a decisão sobre aliases: não confundir com ausência.
local fixtures = {
    {
        name = "candidato de build do Go", a = go_a(A), b = go_b(B),
        cases = {
            { "Unix x86_64", { unix = true, x86_64 = true }, true },
            { "Unix aarch64", { unix = true, x86_64 = false, aarch64 = true }, true },
            { "Windows aarch64", { unix = false, x86_64 = false, aarch64 = true }, false },
            { "Windows sem arch", { unix = false }, false },
            { "Unix sem arch", { unix = true }, UNKNOWN },
            { "família desconhecida, aarch64", { x86_64 = false, aarch64 = true }, UNKNOWN },
            { "família desconhecida, arch fora da lista", { x86_64 = false, aarch64 = false }, false },
            { "Unix, primeira folha desconhecida e segunda falsa", { unix = true, aarch64 = false }, UNKNOWN },
        },
    },
    {
        name = "lf -> nsxiv", a = nsxiv_a(A), b = nsxiv_b(B),
        cases = {
            { "Unix sem exclusão", { unix = true, android = false, openwrt = false }, true },
            { "Android, OpenWrt desconhecido", { unix = true, android = true }, false },
            { "OpenWrt, Android desconhecido", { unix = true, openwrt = true }, false },
            { "Unix, Android desconhecido", { unix = true, openwrt = false }, UNKNOWN },
            { "Unix, OpenWrt desconhecido", { unix = true, android = false }, UNKNOWN },
            { "Windows sem fatos de exclusão", { unix = false }, false },
        },
    },
}

-- Comparar a árvore bruta: sem ordenar, achatar ou remover repetições.
local function same_tree(a, b)
    if a.op ~= b.op or a.name ~= b.name or #a ~= #b then return false end
    for index = 1, #a do
        if not same_tree(a[index], b[index]) then return false end
    end
    return true
end

local trees, checks = 0, 0
for _, fixture in ipairs(fixtures) do
    assert(same_tree(fixture.a, fixture.b), fixture.name .. ": as grafias geraram árvores distintas")
    trees = trees + 1
    for _, case in ipairs(fixture.cases) do
        local label, facts, expected = case[1], case[2], case[3]
        for _, variant in ipairs({ "a", "b" }) do
            local actual = evaluate(fixture[variant], facts)
            assert(actual == expected, ("%s / %s (%s): esperado %s, obtido %s")
                :format(fixture.name, label, variant, tostring(expected), tostring(actual)))
            checks = checks + 1
        end
    end
end
-- Referência independente: não deixar que node normalize as duas grafias
-- do mesmo jeito antes da comparação.
local raw = {
    op = "and",
    { op = "fact", name = "unix" },
    { op = "and", { op = "fact", name = "android" }, { op = "fact", name = "unix" } },
    { op = "fact", name = "unix" },
}
assert(same_tree(A.all(unix, A.all(android, unix), unix), raw),
    "all: a árvore bruta perdeu ordem, aninhamento ou repetições")
assert(same_tree(B.AND(unix, B.AND(android, unix), unix), raw),
    "AND: a árvore bruta perdeu ordem, aninhamento ou repetições")
trees = trees + 2

-- Em ambas as grafias, a mensagem aponta o nome que o autor escreveu.
-- A ausência de fatos continua coberta pelos casos válidos acima.
local invalid = 0
local function rejects(api, name, detail, ...)
    local ok, message = pcall(api[name], ...)
    local expected = name .. ": " .. detail
    assert(not ok and tostring(message):find(expected, 1, true),
        ("esperado %s, obtido %s"):format(expected, tostring(message)))
    invalid = invalid + 1
end

for _, spelling in ipairs({
    { A, "all", "any", "negate" },
    { B, "AND", "OR", "NOT" },
}) do
    local api, conj, disj, neg = spelling[1], spelling[2], spelling[3], spelling[4]
    rejects(api, conj, "esperado ao menos um predicado")
    rejects(api, disj, "esperado ao menos um predicado")
    rejects(api, conj, "argumento 2", unix, nil, cpu.aarch64)
    rejects(api, disj, "argumento 2", cpu.x86_64, nil)
    rejects(api, conj, "argumento 1", false, unix)
    rejects(api, neg, "esperado exatamente um predicado")
    rejects(api, neg, "esperado exatamente um predicado", android, openwrt)
    rejects(api, neg, "argumento 1", nil)
end

print(("A/B: %d verificações de árvore, %d de avaliação e %d de construção passaram (%s)")
    :format(trees, checks, invalid, _VERSION))
