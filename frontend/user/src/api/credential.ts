import { userApi } from './client'

export type ApiProtocol = 'dujiao-next' | 'acg-faka'

export const apiCredentialAPI = {
    getMy: () => userApi.get('/api-credential'),
    apply: () => userApi.post('/api-credential/apply'),
    regenerate: () => userApi.post('/api-credential/regenerate'),
    regenerateAcg: () => userApi.post('/api-credential/acg/regenerate'),
    updateStatus: (data: { is_active: boolean }) => userApi.put('/api-credential/status', data),
    getDocs: (protocol: ApiProtocol) => userApi.get('/api-credential/docs', { params: { protocol } }),
}
