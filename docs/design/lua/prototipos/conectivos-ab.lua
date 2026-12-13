-- Sião (revisor assistido por IA). Experimento da PR #189, não API.
-- Executar na raiz do repo: lua docs/design/lua/prototipos/conectivos-ab.lua
-- Sem I/O de fatos, planner, resolução ou normalização de aliases.
local UNKNOWN = "indeterminado"

local function atom(name)
    return { op = "fact", name = name }
end

local function node(op)
    return function(...) return { op = op, ... } end
end

local AND, OR, NOT = node("and"), node("or"), node("not")
local A = { all = AND, any = OR, negate = NOT }
local B = { AND = AND, OR = OR, NOT = NOT }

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

local checks = 0
for _, fixture in ipairs(fixtures) do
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
print(("A/B: %d verificações passaram (%s)"):format(checks, _VERSION))
