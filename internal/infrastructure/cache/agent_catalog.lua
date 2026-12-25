if op == 'register' then
    local b, key = ARGV[3], ARGV[4]
    if boot == b then
        if get('key') ~= key then return {'denied'} end
        if get('offline') == '1' or protocol ~= ARGV[6] then return {'conflict'} end
        settle(false)
    else
        if online or get('retired:'..b) ~= '' then return {'conflict'} end
        settle(true)
        if boot ~= '' then redis.call('HSET',m,'retired:'..boot,1) end
        redis.call('HSET',m,'boot',b,'key',key,'info',ARGV[5],'protocolVersion',ARGV[6],'offline',0)
        for _,h in ipairs({'codex:', 'pi:'}) do
            redis.call('HDEL',m,h..'generation',h..'committed',h..'digest')
            if get(h..'status') ~= '' then redis.call('HSET',m,h..'status','degraded',h..'stale',1) end
        end
    end
    return heartbeat()
end

if boot == '' then
    if op == 'machine' then redis.call('ZREM',machines,id) end
    return {'missing'}
end

if op == 'machine' then
    settle(false)
    -- 离线只返回登记信息，保留两组 Harness 摘要和状态的空占位。
    if not online then return {'ok',get('info'),get('seen'),'false','','','',''} end
    local out = {'ok',get('info'),get('seen'),tostring(online),
        get('codex:summary'),get('codex:status'),get('pi:summary'),get('pi:status')}
    for _,r in ipairs(redis.call('ZRANGE',active,0,-1)) do
        table.insert(out,summary(r))
    end
    return out
end

if op == 'page' then
    settle(false)
    if not online then return {'conflict'} end
    local h = ARGV[3]..':'
    if get(h..'catalog') == '' then return {'missing'} end
    if get(h..'stale') == '1' or get(h..'catalog') ~= KEYS[3] then return {'conflict'} end
    local page = redis.call('HGET',KEYS[3],'page:'..ARGV[4])
    if not page then return {'invalid'} end
    return {'ok',page}
end

local b,key,h,rev,gen = ARGV[3],ARGV[4],ARGV[5]..':',ARGV[6],ARGV[7]
if boot ~= b or not online then return {'conflict'} end
if get('key') ~= key then return {'denied'} end
local current = get(h..'revision')
if rev ~= (current == '' and '0' or current) then return {'conflict'} end
local stage = KEYS[3]
local part,parts,digest = tonumber(ARGV[8]),tonumber(ARGV[9]),ARGV[10]
local high = get(h..'generation')
-- 比较十进制串，避免 int64 经 Lua double 丢失精度。
if #gen < #high or (#gen == #high and gen < high) then return {'conflict'} end
if get(h..'committed') == gen then
    if get(h..'digest') == digest then return {'committed'} end
    return {'conflict'}
end

if op == 'stage' then
    if protocol ~= '2' and ARGV[15] == 'true' then return {'invalid'} end
    local preferences = protocol == '2' and m or ''
    local meta, page, size = ARGV[11], ARGV[12], tonumber(ARGV[13])
    local bytes = 0
    if high ~= gen then
        if part ~= 0 then return {'conflict'} end
        redis.call('DEL',stage)
        redis.call('HSET',m,h..'generation',gen)
        redis.call('HSET',stage,'meta',meta)
    else
        if redis.call('HGET',stage,'meta') ~= meta then return {'conflict'} end
        local nextPart = tonumber(redis.call('HGET',stage,'next'))
        if part < nextPart then
            if redis.call('HGET',stage,'digest:'..part) ~= digest then return {'conflict'} end
            return {'ok',tostring(nextPart),preferences}
        end
        if part ~= nextPart then return {'conflict'} end
        bytes = tonumber(redis.call('HGET',stage,'bytes'))
    end
    if bytes+size > tonumber(ARGV[14]) then return {'invalid'} end
    redis.call('HSET',stage,'digest:'..part,digest,'page:'..part,page,'next',part+1,'bytes',bytes+size)
    redis.call('EXPIRE',stage,300)
    return {'ok',tostring(part+1),preferences}
end

-- 候选版本由调用方独立构建。发布前重查暂存身份、齐套页数及索引大小。
if op ~= 'publish' or high ~= gen or part+1 ~= parts
    or redis.call('HGET',stage,'next') ~= ARGV[9]
    or redis.call('HGET',stage,'digest:'..part) ~= digest then return {'conflict'} end
local status,summary = ARGV[11],ARGV[12]
if status == 'ready' then
    if redis.call('HLEN',KEYS[4]) ~= tonumber(ARGV[13]) then return {'conflict'} end
    local old = get(h..'catalog')
    if old ~= '' then redis.call('EXPIRE',old,300) end
    redis.call('PEXPIRE',KEYS[4],redis.call('PTTL',m))
    redis.call('HSET',m,h..'catalog',KEYS[4],h..'summary',summary)
    redis.call('HDEL',m,h..'stale')
elseif get(h..'catalog') == '' then
    redis.call('HSET',m,h..'summary',summary)
end
redis.call('HSET',m,h..'status',status,h..'committed',gen,h..'digest',digest)
return {'committed'}
