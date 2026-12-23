local r,digest,input,action,h,w,s = ARGV[3],ARGV[4],ARGV[5],ARGV[6],ARGV[7],ARGV[8],ARGV[9]
local t = taskKey(r)
local previous = redis.call('HGET',t,'digest')
if previous and previous ~= digest then return {'duplicate'} end
settle(false)
if previous then return {'ok',summary(r)} end
if boot == '' then return {'missing'} end
if not online then return {'conflict'} end
local err = targetError(h,w,s,action)
if err then return {err} end
if redis.call('ZCARD',active) >= maxTasks then return {'conflict'} end

-- create 先由用户内的 taskId 排他，bound 后再持有原生会话锁。
if s ~= '' then
    local suffix = target(h,w,s)
    local lock = prefix..'lock:'..suffix
    if redis.call('EXISTS',lock) == 1 then return {'conflict'} end
    redis.call('SET',lock,r,'PX',leaseMs)
    if action == 'send' then redis.call('SET',prefix..'latest:'..suffix,r) end
end
redis.call('HSET',t,'taskId',r,'digest',digest,'input',input,'action',action,'machineId',id,'harness',h,
    'workspaceId',w,'sessionId',s,'state','queued','lastSeq',0,'createdAt',now,'updatedAt',now,'boot',boot)
-- 同毫秒内按微秒排序，截止时间统一由 active 判定。
redis.call('ZADD',queue,now+leaseMs+(clock[2]%1000)/1000,r)
redis.call('EXPIRE',queue,86400+leaseMs/1000)
renew(r)
return {'ok',summary(r)}
