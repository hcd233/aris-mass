local r,digest,input,action,h,w,s = ARGV[3],ARGV[4],ARGV[5],ARGV[6],ARGV[7],ARGV[8],ARGV[9]
if boot == '' then return {'missing'} end
settle(false)
if not online then return {'conflict'} end
local t = taskKey(r)
local previous = redis.call('HGET',t,'digest')
if previous and previous ~= digest then return {'duplicate'} end
if previous then return {'ok',summary(r)} end
-- create 收到 bound 后已经持有会话锁，完整清单要到 done 才能看到新会话。
local suffix = target(h,w,s)
local lock = prefix..'lock:'..suffix
if s ~= '' and redis.call('EXISTS',lock) == 1 then return {'conflict'} end
local err,model,effort = targetError(h,w,s,action,input)
if err then return {err} end
if redis.call('ZCARD',active) >= maxTasks then return {'conflict'} end

-- 只对新任务执行准入。活动任务和已有回执不因其他回放占用预算而失效。
local expired = redis.call('ZRANGEBYSCORE',expiry,'-inf',now,'LIMIT',0,64)
for _,old in ipairs(expired) do release(old) end
if redis.call('HEXISTS',usage,r) == 1 then release(r) end
if (tonumber(redis.call('HGET',usage,'total')) or 0) >= tonumber(ARGV[10]) then
    if #expired == 64 then return {'prune'} end
    return {'limited'}
end

-- create 先由用户内的 taskId 排他，bound 后再持有原生会话锁。
if s ~= '' then
    redis.call('SET',lock,r,'PX',leaseMs)
    if action == 'send' then redis.call('SET',prefix..'latest:'..suffix,r) end
end
redis.call('HSET',t,'taskId',r,'digest',digest,'input',input,'action',action,'machineId',id,'harness',h,
    'workspaceId',w,'sessionId',s,'state','queued','lastSeq',0,'createdAt',now,'updatedAt',now,'boot',boot)
-- 原始 input 用于成功偏好回写，摘要也不因隐式选择改变。
if model then redis.call('HSET',t,'inheritedModel',model,'inheritedEffort',effort or '') end
-- 同毫秒内按微秒排序，截止时间统一由 active 判定。
redis.call('ZADD',queue,now+leaseMs+(clock[2]%1000)/1000,r)
redis.call('EXPIRE',queue,86400+leaseMs/1000)
renew(r)
return {'ok',summary(r)}
