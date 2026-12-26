if op ~= 'machine' and op ~= 'page' and revoked() then return {'denied'} end

if op == 'register' then
    local b, key = ARGV[3], ARGV[4]
    if boot == '' then
        redis.call('ZREMRANGEBYSCORE',machines,'-inf',now-machineTTL*1000)
        if not redis.call('ZSCORE',machines,id) and redis.call('ZCARD',machines) >= machineLimit then
            return {'limited'}
        end
    end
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
        get('codex:summary'),catalogStatus('codex:'),get('pi:summary'),catalogStatus('pi:')}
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
    if get(h..'catalog') ~= KEYS[3] or not catalogVisible(h) then return {'conflict'} end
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
    if get(h..'digest') ~= digest then return {'conflict'} end
    if get(h..'status') ~= 'ready' or catalogVisible(h) then
        -- 同一末页可由多个副本并发构建。仅回收败者的独立候选，保留原请求重放的已发布版本。
        if op == 'publish' and ARGV[11] == 'ready' and KEYS[4] ~= get(h..'catalog') then
            redis.call('UNLINK',KEYS[4])
        end
        return {'committed'}
    end
    -- 旧副本发布未清 stale。同代重试须从完整暂存重建，否则返回冲突要求重扫。
end

if op == 'stage' then
    if protocol ~= '2' and ARGV[16] == 'true' then return {'invalid'} end
    local preferences = protocol == '2' and m or ''
    local meta, page, size = ARGV[11], ARGV[12], tonumber(ARGV[13])
    local bytes = 0
    if high ~= gen then
        if part ~= 0 then return {'conflict'} end
        redis.call('UNLINK',stage)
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
    -- 每页定长摘要按顺序拼接；重复页已在上面返回，不重复计入。
    local content = (redis.call('HGET',stage,'content') or '')..ARGV[15]
    local catalog = get(h..'catalog')
    -- 首段指纹包含 BootID；缺页或指针不匹配时也不能复用。
    if part+1 == parts and #content == parts * #ARGV[15] and catalogStatus(h) == 'ready'
        and get(h..'contentKey') == catalog and content == get(h..'content') then
        redis.call('HSET',m,h..'committed',gen,h..'digest',digest)
        redis.call('UNLINK',stage)
        return {'committed'}
    end
    redis.call('HSET',stage,'digest:'..part,digest,'page:'..part,page,'next',part+1,'bytes',bytes+size,'content',content)
    redis.call('EXPIRE',stage,stageSeconds)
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
    if old ~= '' then redis.call('UNLINK',old) end
    redis.call('PEXPIRE',KEYS[4],redis.call('PTTL',m))
    redis.call('HSET',m,h..'catalog',KEYS[4],h..'catalogBoot',boot,h..'summary',summary,
        h..'contentKey',KEYS[4],h..'content',redis.call('HGET',stage,'content') or '')
    redis.call('HDEL',m,h..'stale')
elseif get(h..'catalog') == '' then
    redis.call('HSET',m,h..'summary',summary)
end
redis.call('HSET',m,h..'status',status,h..'committed',gen,h..'digest',digest)
redis.call('UNLINK',stage)
return {'committed'}
