package dao

var (
	userDAOSingleton            *UserDAO
	messageDAOSingleton         *MessageDAO
	sessionDAOSingleton         *SessionDAO
	toolDAOSingleton            *ToolDAO
	endpointDAOSingleton        *EndpointDAO
	oauthCredentialDAOSingleton *EndpointOAuthCredentialDAO
	modelDAOSingleton           *ModelDAO
	proxyAPIKeyDAOSingleton     *ProxyAPIKeyDAO
	modelCallAuditDAOSingleton  *ModelCallAuditDAO
	triggerDAOSingleton         *TriggerDAO
	cronJobDAOSingleton         *CronJobDAO
	cronCallAuditDAOSingleton   *CronCallAuditDAO
)

func init() {
	userDAOSingleton = &UserDAO{}
	messageDAOSingleton = &MessageDAO{}
	sessionDAOSingleton = &SessionDAO{}
	toolDAOSingleton = &ToolDAO{}
	endpointDAOSingleton = &EndpointDAO{}
	oauthCredentialDAOSingleton = &EndpointOAuthCredentialDAO{}
	modelDAOSingleton = &ModelDAO{}
	proxyAPIKeyDAOSingleton = &ProxyAPIKeyDAO{}
	modelCallAuditDAOSingleton = &ModelCallAuditDAO{}
	triggerDAOSingleton = &TriggerDAO{}
	cronJobDAOSingleton = &CronJobDAO{}
	cronCallAuditDAOSingleton = &CronCallAuditDAO{}
}

// GetUserDAO 获取用户DAO
func GetUserDAO() *UserDAO {
	return userDAOSingleton
}

// GetMessageDAO 获取消息DAO
func GetMessageDAO() *MessageDAO {
	return messageDAOSingleton
}

// GetSessionDAO 获取会话DAO
func GetSessionDAO() *SessionDAO {
	return sessionDAOSingleton
}

// GetToolDAO 获取工具DAO
func GetToolDAO() *ToolDAO {
	return toolDAOSingleton
}

// GetEndpointDAO 获取Endpoint表DAO
func GetEndpointDAO() *EndpointDAO {
	return endpointDAOSingleton
}

// GetEndpointOAuthCredentialDAO 获取OAuth凭据表DAO
func GetEndpointOAuthCredentialDAO() *EndpointOAuthCredentialDAO {
	return oauthCredentialDAOSingleton
}

// GetModelDAO 获取Model表DAO
func GetModelDAO() *ModelDAO {
	return modelDAOSingleton
}

// GetProxyAPIKeyDAO 获取代理API密钥DAO
func GetProxyAPIKeyDAO() *ProxyAPIKeyDAO {
	return proxyAPIKeyDAOSingleton
}

// GetModelCallAuditDAO 获取模型调用审计DAO
func GetModelCallAuditDAO() *ModelCallAuditDAO {
	return modelCallAuditDAOSingleton
}

func GetTriggerDAO() *TriggerDAO {
	return triggerDAOSingleton
}

// GetCronJobDAO 获取 CronJob DAO
func GetCronJobDAO() *CronJobDAO {
	return cronJobDAOSingleton
}

// GetCronCallAuditDAO 获取 CronCallAudit DAO
func GetCronCallAuditDAO() *CronCallAuditDAO {
	return cronCallAuditDAOSingleton
}
