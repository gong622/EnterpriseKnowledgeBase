<template>
  <div class="kb-container">
    <el-header class="header">
      <el-button @click="$router.push('/menu')">← 返回</el-button>
      <h1>知识库管理</h1>
      <el-button type="primary" @click="createDialogVisible = true">+ 新建知识库</el-button>
    </el-header>

    <el-main class="main">
      <el-empty v-if="!loading && kbs.length === 0" description="还没有知识库，点击右上角新建" />

      <el-row :gutter="16">
        <el-col :span="8" v-for="kb in kbs" :key="kb.id">
          <el-card class="kb-card" shadow="hover">
            <div class="kb-card-head">
              <span class="kb-name">{{ kb.name }}</span>
              <el-tag size="small" type="info">部门 {{ kb.dept_id }}</el-tag>
            </div>
            <div class="kb-card-actions">
              <el-button size="small" type="primary" @click="openKB(kb)">文档管理</el-button>
              <el-button size="small" type="danger" plain @click="removeKB(kb)">删除</el-button>
            </div>
          </el-card>
        </el-col>
      </el-row>

      <!-- 文档管理抽屉 -->
      <el-drawer v-model="drawerVisible" :title="`文档管理 - ${currentKB && currentKB.name}`" size="55%">
        <div class="doc-toolbar">
          <el-upload
            :show-file-list="false"
            :http-request="doUpload"
            accept=".md,.txt,.pdf,.docx"
          >
            <el-button type="primary" :loading="uploading">上传文档（md/txt/pdf/docx）</el-button>
          </el-upload>
          <span class="doc-hint">上传后由后台异步解析切片并向量化，状态可实时刷新</span>
        </div>

        <el-table :data="docs" v-loading="docLoading" size="small">
          <el-table-column prop="file_name" label="文件名" min-width="180" />
          <el-table-column prop="file_type" label="类型" width="70" />
          <el-table-column label="解析状态" width="100">
            <template #default="{ row }">
              <el-tag :type="statusTagType(row.status)" size="small">{{ statusText(row.status) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="chunk_count" label="切片数" width="70" />
          <el-table-column prop="page_count" label="页数" width="60" />
          <el-table-column prop="chunk_strategy" label="切片策略" width="90" />
          <el-table-column label="操作" width="170">
            <template #default="{ row }">
              <el-button size="small" @click="refreshOne(row)">刷新状态</el-button>
              <el-button size="small" @click="showACL(row)">授权</el-button>
              <el-button size="small" type="danger" plain @click="removeDoc(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
        <div v-if="currentDocErr" class="doc-err">{{ currentDocErr }}</div>
      </el-drawer>

      <!-- 新建知识库对话框 -->
      <el-dialog v-model="createDialogVisible" title="新建知识库" width="420px">
        <el-input v-model="newKBName" placeholder="知识库名称，如：人力资源部制度库" maxlength="50" />
        <template #footer>
          <el-button @click="createDialogVisible = false">取消</el-button>
          <el-button type="primary" :loading="creating" @click="createKB">创建</el-button>
        </template>
      </el-dialog>

      <!-- 文档授权对话框 -->
      <el-dialog v-model="aclDialogVisible" title="文档跨部门授权（ACL）" width="420px">
        <p class="acl-hint">输入部门 ID 列表（逗号分隔），这些部门的成员将可以检索到该文档。留空表示清除全部授权。</p>
        <el-input v-model="aclInput" placeholder="如：2,3" />
        <template #footer>
          <el-button @click="aclDialogVisible = false">取消</el-button>
          <el-button type="primary" :loading="aclSaving" @click="saveACL">保存</el-button>
        </template>
      </el-dialog>
    </el-main>
  </div>
</template>

<script>
import api from '../utils/api'
import { ElMessage, ElMessageBox } from 'element-plus'

export default {
  name: 'KnowledgeBaseView',
  data() {
    return {
      loading: false,
      kbs: [],
      drawerVisible: false,
      currentKB: null,
      docs: [],
      docLoading: false,
      uploading: false,
      createDialogVisible: false,
      creating: false,
      newKBName: '',
      aclDialogVisible: false,
      aclSaving: false,
      aclInput: '',
      aclDoc: null,
      currentDocErr: ''
    }
  },
  mounted() {
    this.loadKBs()
  },
  methods: {
    async loadKBs() {
      this.loading = true
      try {
        const res = await api.get('/kb-base/kb')
        if (res.data.status_code === 1000) {
          this.kbs = res.data.kbs || []
        } else {
          ElMessage.error(res.data.status_msg || '加载失败')
        }
      } catch (e) {
        ElMessage.error('网络错误')
      } finally {
        this.loading = false
      }
    },
    async createKB() {
      if (!this.newKBName.trim()) {
        ElMessage.warning('请输入知识库名称')
        return
      }
      this.creating = true
      try {
        const res = await api.post('/kb-base/kb', { name: this.newKBName.trim() })
        if (res.data.status_code === 1000) {
          ElMessage.success('创建成功')
          this.createDialogVisible = false
          this.newKBName = ''
          this.loadKBs()
        } else {
          ElMessage.error(res.data.status_msg || '创建失败')
        }
      } catch (e) {
        ElMessage.error(e.response?.data?.status_msg || '创建失败')
      } finally {
        this.creating = false
      }
    },
    async removeKB(kb) {
      try {
        await ElMessageBox.confirm(`确定删除知识库「${kb.name}」及其全部文档与切片？`, '危险操作', { type: 'warning' })
      } catch { return }
      try {
        const res = await api.delete(`/kb-base/kb/${kb.id}`)
        if (res.data.status_code === 1000) {
          ElMessage.success('已删除')
          this.loadKBs()
        } else {
          ElMessage.error(res.data.status_msg || '删除失败')
        }
      } catch (e) {
        ElMessage.error('删除失败')
      }
    },
    openKB(kb) {
      this.currentKB = kb
      this.drawerVisible = true
      this.loadDocs()
    },
    async loadDocs() {
      if (!this.currentKB) return
      this.docLoading = true
      try {
        const res = await api.get(`/kb-base/kb/${this.currentKB.id}/documents`)
        if (res.data.status_code === 1000) {
          this.docs = res.data.documents || []
        } else {
          ElMessage.error(res.data.status_msg || '加载文档失败')
        }
      } catch (e) {
        ElMessage.error('加载文档失败')
      } finally {
        this.docLoading = false
      }
    },
    async doUpload({ file }) {
      this.uploading = true
      try {
        const form = new FormData()
        form.append('file', file)
        const res = await api.post(`/kb-base/kb/${this.currentKB.id}/documents`, form, {
          headers: { 'Content-Type': 'multipart/form-data' }
        })
        if (res.data.status_code === 1000) {
          ElMessage.success('上传成功，后台解析中')
          this.loadDocs()
        } else {
          ElMessage.error(res.data.status_msg || '上传失败')
        }
      } catch (e) {
        ElMessage.error(e.response?.data?.status_msg || '上传失败')
      } finally {
        this.uploading = false
      }
    },
    async refreshOne(row) {
      try {
        const res = await api.get(`/kb-base/kb/${this.currentKB.id}/documents/${row.id}`)
        if (res.data.status_code === 1000) {
          const idx = this.docs.findIndex(d => d.id === row.id)
          if (idx >= 0) this.docs[idx] = res.data.document
          if (res.data.document.status === 'failed') {
            ElMessage.error(`解析失败: ${res.data.document.err_msg}`)
          }
        }
      } catch (e) { /* ignore */ }
    },
    async removeDoc(row) {
      try {
        await ElMessageBox.confirm(`确定删除文档「${row.file_name}」？`, '提示', { type: 'warning' })
      } catch { return }
      try {
        const res = await api.delete(`/kb-base/kb/${this.currentKB.id}/documents/${row.id}`)
        if (res.data.status_code === 1000) {
          ElMessage.success('已删除')
          this.loadDocs()
        } else {
          ElMessage.error(res.data.status_msg || '删除失败')
        }
      } catch (e) {
        ElMessage.error('删除失败')
      }
    },
    async showACL(row) {
      this.aclDoc = row
      this.aclInput = ''
      this.aclDialogVisible = true
      try {
        const res = await api.get(`/kb-base/kb/${this.currentKB.id}/documents/${row.id}/acl`)
        if (res.data.status_code === 1000 && Array.isArray(res.data.deptIds)) {
          this.aclInput = res.data.deptIds.join(',')
        }
      } catch (e) { /* ignore */ }
    },
    async saveACL() {
      if (!this.aclDoc) return
      const deptIds = this.aclInput
        .split(/[,，\s]+/)
        .filter(s => s !== '')
        .map(s => parseInt(s, 10))
        .filter(n => !isNaN(n))
      this.aclSaving = true
      try {
        const res = await api.put(`/kb-base/kb/${this.currentKB.id}/documents/${this.aclDoc.id}/acl`, { deptIds })
        if (res.data.status_code === 1000) {
          ElMessage.success('授权已更新')
          this.aclDialogVisible = false
        } else {
          ElMessage.error(res.data.status_msg || '保存失败')
        }
      } catch (e) {
        ElMessage.error('保存失败')
      } finally {
        this.aclSaving = false
      }
    },
    statusTagType(status) {
      return { parsed: 'success', pending: 'info', parsing: 'warning', failed: 'danger' }[status] || 'info'
    },
    statusText(status) {
      return { parsed: '已解析', pending: '等待解析', parsing: '解析中', failed: '失败' }[status] || status
    }
  }
}
</script>

<style scoped>
.kb-container {
  min-height: 100vh;
  background: #f5f7fa;
  display: flex;
  flex-direction: column;
}

.header {
  background: #fff;
  display: flex;
  align-items: center;
  gap: 16px;
  box-shadow: 0 1px 4px rgba(0, 21, 41, 0.08);
}

.header h1 {
  font-size: 20px;
  margin: 0;
  flex: 1;
}

.main {
  padding: 20px;
}

.kb-card {
  margin-bottom: 16px;
}

.kb-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.kb-name {
  font-size: 16px;
  font-weight: 600;
}

.kb-card-actions {
  margin-top: 12px;
}

.doc-toolbar {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
}

.doc-hint {
  color: #909399;
  font-size: 12px;
}

.doc-err {
  color: #f56c6c;
  font-size: 12px;
  margin-top: 8px;
}

.acl-hint {
  color: #909399;
  font-size: 12px;
  margin-bottom: 10px;
}
</style>
