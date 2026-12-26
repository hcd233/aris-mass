if boot == '' then return {'missing'} end
if boot ~= ARGV[3] then return {'conflict'} end
if get('key') ~= ARGV[4] then return {'denied'} end
if op == 'offline' then
    settle(true)
    redis.call('HSET',m,'offline',1)
    return {'ok'}
end
-- 每次等待重入都要检查，包括原 pollId 的回执重取。检查与出队在同一脚本中。
if revoked() then return {'denied'} end
if get('offline') == '1' then return {'conflict'} end

local poll,capacity,digest,phase = ARGV[5],tonumber(ARGV[6]),ARGV[7],ARGV[8]
-- 缺失或仍在等待的回执落为空结果，同时阻止同一轮迟到的原始请求再次出队。
if phase == 'receipt' then capacity = 0 end
local receipt = prefix..'poll:'..id..':'..boot..':'..poll
local saved = redis.call('HMGET',receipt,'digest','result')
if saved[1] and saved[1] ~= digest then return {'duplicate'} end
local delivered = saved[2]
local retry = delivered ~= false

-- 写入落地或租约失效后立即答复，让守护进程及时核实终态并重新获取清单版本。
for i=9,#ARGV do
    if (tonumber(redis.call('ZSCORE',active,ARGV[i])) or 0) <= now then
        phase = 'final'
        break
    end
end

-- 相同 pollId 在等待期间只占一个回执，空串表示已完成的空结果。
if saved[1] and not retry and phase == 'wait' and redis.call('ZCARD',queue) == 0 then
    return {'wait'}
end
settle(false)
local out = heartbeat()
-- 领取耗时与队列余量仅用于服务端观测。重试相同回执不重复记账。
out[5],out[6],out[7] = '','',''
local confirmed = {}
local function confirm(r)
    local deadline = tonumber(redis.call('ZSCORE',active,r))
    if not deadline or deadline <= now then return false end
    local fields = redis.call('HMGET',taskKey(r),'state','machineId','boot')
    if fields[1] ~= 'running' or fields[2] ~= id or fields[3] ~= boot then return false end
    if confirmed[r] then return true end
    confirmed[r] = true
    if not retry then
        renew(r)
        deadline = now+leaseMs
    end
    table.insert(out,r)
    table.insert(out,tostring(deadline-now))
    return true
end
for i=9,#ARGV do confirm(ARGV[i]) end

-- 旧队列没有固定选择时也不能在领取时突然改用另一模型。
local function matchesSelection(v)
    local err,model,effort = targetError(v[5],v[6],v[7],v[4],v[9])
    return not err and model == (v[10] or nil) and (effort or '') == (v[11] or '')
end

if not retry then
    delivered = ''
    local queued = redis.call('ZCARD',queue)
    local running = redis.call('ZCARD',active)-queued
    if capacity > 0 and running < maxRunning then
        if queued == 0 and phase == 'wait' then
            redis.call('HSET',receipt,'digest',digest)
            redis.call('EXPIRE',receipt,120)
            return {'wait'}
        end
        for _,r in ipairs(redis.call('ZRANGE',queue,0,maxTasks-1)) do
            local t = taskKey(r)
            local v = redis.call('HMGET',t,'state','machineId','boot','action','harness','workspaceId','sessionId',
                'createdAt','input','inheritedModel','inheritedEffort')
            if v[1] ~= 'queued' or v[2] ~= id then
                redis.call('ZREM',queue,r)
            elseif v[3] ~= boot or not matchesSelection(v)
                or (v[7] ~= '' and redis.call('GET',prefix..'lock:'..target(v[5],v[6],v[7])) ~= r) then
                failTask(r,'target_changed')
            else
                delivered = r
                redis.call('ZREM',queue,r)
                redis.call('HSET',t,'state','running','poll',poll,'updatedAt',now)
                out[6] = tostring(math.max(0,now-(tonumber(v[8]) or now)))
                out[7] = tostring(redis.call('ZCARD',queue))
                break
            end
        end
    end
    redis.call('HSET',receipt,'digest',digest,'result',delivered)
    redis.call('EXPIRE',receipt,120)
end

if delivered ~= '' and redis.call('HGET',taskKey(delivered),'poll') == poll and confirm(delivered) then
    local v = redis.call('HMGET',taskKey(delivered),'input','inheritedModel','inheritedEffort')
    out[5] = v[1]
    if v[2] then
        -- 同一 pollId 重试仍交付首次领取的值，不重新解释已改变的清单。
        local task = cjson.decode(v[1])
        task.modelKey = v[2]
        if v[3] ~= '' then task.effort = v[3] end
        out[5] = cjson.encode(task)
    end
end
return out
