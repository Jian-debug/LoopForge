-- Add a separate gstack-inspired product planning SOP.
-- This is a manual catalog-data migration; production startup does not apply it.
SET NAMES utf8mb4;

SET @gstack_mit_license = CONCAT(
    'MIT License', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
    'Copyright (c) 2026 Garry Tan', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
    'Permission is hereby granted, free of charge, to any person obtaining a copy', CONVERT(CHAR(10) USING utf8mb4),
    'of this software and associated documentation files (the "Software"), to deal', CONVERT(CHAR(10) USING utf8mb4),
    'in the Software without restriction, including without limitation the rights', CONVERT(CHAR(10) USING utf8mb4),
    'to use, copy, modify, merge, publish, distribute, sublicense, and/or sell', CONVERT(CHAR(10) USING utf8mb4),
    'copies of the Software, and to permit persons to whom the Software is', CONVERT(CHAR(10) USING utf8mb4),
    'furnished to do so, subject to the following conditions:', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
    'The above copyright notice and this permission notice shall be included in all', CONVERT(CHAR(10) USING utf8mb4),
    'copies or substantial portions of the Software.', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
    'THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR', CONVERT(CHAR(10) USING utf8mb4),
    'IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,', CONVERT(CHAR(10) USING utf8mb4),
    'FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE', CONVERT(CHAR(10) USING utf8mb4),
    'AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER', CONVERT(CHAR(10) USING utf8mb4),
    'LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,', CONVERT(CHAR(10) USING utf8mb4),
    'OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE', CONVERT(CHAR(10) USING utf8mb4),
    'SOFTWARE.'
);

INSERT IGNORE INTO generic_templates (id, name, payload, updated_at)
VALUES (
    'generic-gstack-product-planning',
    'gstack 需求分析与方案设计 SOP',
    JSON_OBJECT(
        'Workflow', JSON_OBJECT(
            'version', 1,
            'updatedAt', '2026-11-23T00:00:00Z',
            'id', 'generic-gstack-product-planning',
            'name', 'gstack 需求分析与方案设计 SOP',
            'revision', 1,
            'publishedRevision', 1,
            'status', 'published',
            'description', '参考 gstack 的 Office Hours → Spec → CEO Review → Design Review → Eng Review 工作步骤，先厘清问题和需求，再形成产品与工程方案；关键方向由人工确认。所有 Agent 节点使用 Codex，只交付文档，不编写或修改代码。',
            'sandboxProfileId', 'generic-docker',
            'sopLane', 'product',
            'generic', TRUE,
            'owner', 'LoopForge',
            'tags', JSON_ARRAY('public', 'product', 'gstack-inspired'),
            'nodes', JSON_ARRAY(
                JSON_OBJECT(
                    'id', 'office-hours', 'name', '问题探索 · Office Hours', 'type', 'agent',
                    'agentId', 'generic-gstack-product-office-hours', 'maxAttempts', 2,
                    'position', JSON_OBJECT('x', 100, 'y', 150),
                    'artifactOutputs', JSON_ARRAY(JSON_OBJECT('name', 'problem-framing', 'path', 'problem-framing.md', 'mediaType', 'text/markdown', 'required', TRUE))
                ),
                JSON_OBJECT(
                    'id', 'confirm-direction', 'name', '人工确认问题方向', 'type', 'approval',
                    'taskPrompt', '请检查 problem-framing.md 中的目标用户、实际痛点、当前做法、关键前提、待确认问题和推荐方向。信息有误或还需补充时请拒绝并写明修正意见；确认方向后再批准进入需求规格化。',
                    'maxAttempts', 1, 'rejectTo', 'office-hours',
                    'position', JSON_OBJECT('x', 345, 'y', 150)
                ),
                JSON_OBJECT(
                    'id', 'spec', 'name', '需求规格化 · Spec', 'type', 'agent',
                    'agentId', 'generic-gstack-product-spec', 'maxAttempts', 2,
                    'position', JSON_OBJECT('x', 590, 'y', 150),
                    'artifactOutputs', JSON_ARRAY(JSON_OBJECT('name', 'requirement', 'path', 'requirement.md', 'mediaType', 'text/markdown', 'required', TRUE))
                ),
                JSON_OBJECT(
                    'id', 'ceo-review', 'name', '价值与范围评审 · CEO Review', 'type', 'agent',
                    'agentId', 'generic-gstack-product-ceo-review', 'maxAttempts', 2,
                    'position', JSON_OBJECT('x', 835, 'y', 150),
                    'artifactOutputs', JSON_ARRAY(JSON_OBJECT('name', 'scope-review', 'path', 'scope-review.md', 'mediaType', 'text/markdown', 'required', TRUE))
                ),
                JSON_OBJECT(
                    'id', 'confirm-scope', 'name', '人工确认范围建议', 'type', 'approval',
                    'taskPrompt', '请检查 scope-review.md 中的范围模式、推荐做法、收益、代价和未采纳选项。通过即确认按推荐范围继续；如需改选或调整，请拒绝并写明决定和理由。',
                    'maxAttempts', 1, 'rejectTo', 'ceo-review',
                    'position', JSON_OBJECT('x', 1080, 'y', 150)
                ),
                JSON_OBJECT(
                    'id', 'design-review', 'name', '交互方案评审 · Design Review', 'type', 'agent',
                    'agentId', 'generic-gstack-product-design-review', 'maxAttempts', 2,
                    'position', JSON_OBJECT('x', 1325, 'y', 150),
                    'artifactOutputs', JSON_ARRAY(JSON_OBJECT('name', 'design-review', 'path', 'design-review.md', 'mediaType', 'text/markdown', 'required', TRUE))
                ),
                JSON_OBJECT(
                    'id', 'eng-review', 'name', '工程方案评审 · Eng Review', 'type', 'agent',
                    'agentId', 'generic-gstack-product-eng-review', 'maxAttempts', 2,
                    'position', JSON_OBJECT('x', 1570, 'y', 150),
                    'artifactOutputs', JSON_ARRAY(JSON_OBJECT('name', 'design', 'path', 'design.md', 'mediaType', 'text/markdown', 'required', TRUE))
                ),
                JSON_OBJECT(
                    'id', 'independent-review', 'name', '独立文档复核', 'type', 'agent',
                    'agentId', 'generic-gstack-product-plan-review', 'maxAttempts', 2,
                    'position', JSON_OBJECT('x', 1815, 'y', 150),
                    'artifactOutputs', JSON_ARRAY(JSON_OBJECT('name', 'review', 'path', 'review.md', 'mediaType', 'text/markdown', 'required', TRUE))
                ),
                JSON_OBJECT(
                    'id', 'accept', 'name', '人工验收方案', 'type', 'approval',
                    'taskPrompt', '请综合检查 requirement.md、scope-review.md、design-review.md、design.md 和 review.md。批准表示需求与方案可作为后续实现依据；需要修改时请拒绝并写明具体意见，流程会从需求规格化重新执行。',
                    'maxAttempts', 1, 'rejectTo', 'spec',
                    'position', JSON_OBJECT('x', 2060, 'y', 150)
                ),
                JSON_OBJECT(
                    'id', 'deliver', 'name', '交付汇总', 'type', 'agent',
                    'agentId', 'generic-gstack-product-deliver', 'maxAttempts', 2,
                    'position', JSON_OBJECT('x', 2305, 'y', 150),
                    'artifactOutputs', JSON_ARRAY(JSON_OBJECT('name', 'delivery', 'path', 'delivery.md', 'mediaType', 'text/markdown', 'required', TRUE))
                )
            ),
            'edges', JSON_ARRAY(
                JSON_OBJECT('id', 'e-0', 'source', 'office-hours', 'target', 'confirm-direction', 'when', 'success'),
                JSON_OBJECT('id', 'e-1', 'source', 'confirm-direction', 'target', 'spec', 'when', 'success'),
                JSON_OBJECT('id', 'e-2', 'source', 'spec', 'target', 'ceo-review', 'when', 'success'),
                JSON_OBJECT('id', 'e-3', 'source', 'ceo-review', 'target', 'confirm-scope', 'when', 'success'),
                JSON_OBJECT('id', 'e-4', 'source', 'confirm-scope', 'target', 'design-review', 'when', 'success'),
                JSON_OBJECT('id', 'e-5', 'source', 'design-review', 'target', 'eng-review', 'when', 'success'),
                JSON_OBJECT('id', 'e-6', 'source', 'eng-review', 'target', 'independent-review', 'when', 'success'),
                JSON_OBJECT('id', 'e-7', 'source', 'independent-review', 'target', 'accept', 'when', 'success'),
                JSON_OBJECT('id', 'e-8', 'source', 'accept', 'target', 'deliver', 'when', 'success')
            )
        ),
        'Agents', JSON_ARRAY(
            JSON_OBJECT(
                'version', 1, 'updatedAt', '2026-11-23T00:00:00Z',
                'id', 'generic-gstack-product-office-hours', 'name', '问题探索 · Office Hours',
                'description', 'Codex 执行 gstack Office Hours 风格的问题探索与前提挑战。',
                'executorId', 'codex', 'rules', JSON_ARRAY('generic-gstack-product-documents'),
                'skills', JSON_ARRAY('generic-gstack-office-hours'), 'mcpServers', JSON_ARRAY(),
                'prompt', CONCAT(
                    '先弄清楚用户真正要解决的问题，再讨论方案。识别具体使用者、当前做法、实际损失、为什么现在处理、成功结果和关键限制；挑战请求中的未经证实前提，提出至少两个不同方向并给出推荐。把已确认事实、推断、假设和待回答问题分开。LoopForge 在此节点不能逐问交互：把最关键的问题和推荐方向写入 problem-framing.md，下一人工审批节点负责确认；没有答案的地方不得自行补造。只写文档，不写代码。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '### 输入', CONVERT(CHAR(10) USING utf8mb4), '- 任务需求：{{input}}', CONVERT(CHAR(10) USING utf8mb4), '- 仓库上下文：{{repository}}'
                )
            ),
            JSON_OBJECT(
                'version', 1, 'updatedAt', '2026-11-23T00:00:00Z',
                'id', 'generic-gstack-product-spec', 'name', '需求规格化 · Spec',
                'description', 'Codex 将已确认的问题整理为可执行、可验收的需求规格。',
                'executorId', 'codex', 'rules', JSON_ARRAY('generic-gstack-product-documents'),
                'skills', JSON_ARRAY('generic-gstack-spec'), 'mcpServers', JSON_ARRAY(),
                'prompt', CONCAT(
                    '依据已确认的 problem-framing.md 和用户原始要求，把目标转成可执行需求，写入 requirement.md。说明谁关心、为什么重要、现状证据（若有仓库则引用文件和行号）、功能范围、非目标、用户场景、业务规则、优先级、可验证验收标准、依赖、风险、假设和待确认项。将产品需求与技术方案分开；不确定或缺少现状证据时明确标记，不得推测成事实。只写文档，不写代码。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '### 输入', CONVERT(CHAR(10) USING utf8mb4), '- 任务需求：{{input}}', CONVERT(CHAR(10) USING utf8mb4), '- 仓库上下文：{{repository}}'
                )
            ),
            JSON_OBJECT(
                'version', 1, 'updatedAt', '2026-11-23T00:00:00Z',
                'id', 'generic-gstack-product-ceo-review', 'name', '价值与范围评审 · CEO Review',
                'description', 'Codex 挑战价值、范围和优先级，给出用户可确认的取舍建议。',
                'executorId', 'codex', 'rules', JSON_ARRAY('generic-gstack-product-documents'),
                'skills', JSON_ARRAY('generic-gstack-plan-ceo-review'), 'mcpServers', JSON_ARRAY(),
                'prompt', CONCAT(
                    '冷读 requirement.md，检查问题是否值得解决、目标是否绑定真实用户结果、范围是否过大或过小。用扩展、选择性扩展、保持范围、缩小范围四种视角中的适用视角提出取舍；给出至少两个可行范围方案，比较价值、成本、风险和延后事项，并推荐一个最符合用户目标的方案。不得把新增范围当作已获批准；把建议和理由写入 scope-review.md，等待下一人工审批节点确认。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '### 输入', CONVERT(CHAR(10) USING utf8mb4), '- 任务需求：{{input}}', CONVERT(CHAR(10) USING utf8mb4), '- 仓库上下文：{{repository}}'
                )
            ),
            JSON_OBJECT(
                'version', 1, 'updatedAt', '2026-11-23T00:00:00Z',
                'id', 'generic-gstack-product-design-review', 'name', '交互方案评审 · Design Review',
                'description', 'Codex 检查产品交互计划；无界面范围时记录不适用理由。',
                'executorId', 'codex', 'rules', JSON_ARRAY('generic-gstack-product-documents'),
                'skills', JSON_ARRAY('generic-gstack-plan-design-review'), 'mcpServers', JSON_ARRAY(),
                'prompt', CONCAT(
                    '阅读 requirement.md 与 scope-review.md。若范围包含页面、表单、看板或其他用户界面，检查信息顺序、关键用户旅程、加载/空/错误/成功/部分成功状态、响应式意图和基础无障碍要求，指出需要在最终方案中落实的决定，写入 design-review.md。若完全不涉及用户界面，在文件中写明 N/A 和判断依据后结束本节点。不要编写代码或虚构视觉验证。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '### 输入', CONVERT(CHAR(10) USING utf8mb4), '- 任务需求：{{input}}', CONVERT(CHAR(10) USING utf8mb4), '- 仓库上下文：{{repository}}'
                )
            ),
            JSON_OBJECT(
                'version', 1, 'updatedAt', '2026-11-23T00:00:00Z',
                'id', 'generic-gstack-product-eng-review', 'name', '工程方案评审 · Eng Review',
                'description', 'Codex 把已确认需求落实为架构、数据流、边界情况和验证计划。',
                'executorId', 'codex', 'rules', JSON_ARRAY('generic-gstack-product-documents'),
                'skills', JSON_ARRAY('generic-gstack-plan-eng-review'), 'mcpServers', JSON_ARRAY(),
                'prompt', CONCAT(
                    '依据 requirement.md、scope-review.md 和 design-review.md 编写 design.md。明确推荐实现路径、关键组件及职责、数据流、状态与错误路径、接口/数据影响（仅在有可读仓库证据时填写）、权限与安全、性能与兼容性风险、测试矩阵、上线/回滚步骤和分阶段顺序。区分已核实的现状、设计决定和假设；没有仓库时不要描述不存在的代码、接口或表。拒绝写代码或执行 Git 操作。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '### 输入', CONVERT(CHAR(10) USING utf8mb4), '- 任务需求：{{input}}', CONVERT(CHAR(10) USING utf8mb4), '- 仓库上下文：{{repository}}'
                )
            ),
            JSON_OBJECT(
                'version', 1, 'updatedAt', '2026-11-23T00:00:00Z',
                'id', 'generic-gstack-product-plan-review', 'name', '独立文档复核',
                'description', 'Codex 以新的执行回合冷读需求与方案，检查遗漏和矛盾。',
                'executorId', 'codex', 'rules', JSON_ARRAY('generic-gstack-product-documents'),
                'skills', JSON_ARRAY('generic-gstack-spec', 'generic-gstack-plan-eng-review'), 'mcpServers', JSON_ARRAY(),
                'prompt', CONCAT(
                    '以独立审查者身份重新阅读 requirement.md、scope-review.md、design-review.md 和 design.md，不依赖前序 Agent 的结论。逐项核对需求、范围、方案和验收标准的一致性；检查无证据事实、遗漏状态、错误路径、安全风险、未覆盖验收项和未落实的人工作出的决定。将问题按阻断/重要/一般分级，注明文件、章节、影响和建议，写入 review.md。没有阻断项写 ACCEPT；有阻断项写 REVISE。此节点是新的 Codex 执行回合，不代表跨模型评审。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '### 输入', CONVERT(CHAR(10) USING utf8mb4), '- 任务需求：{{input}}', CONVERT(CHAR(10) USING utf8mb4), '- 仓库上下文：{{repository}}'
                )
            ),
            JSON_OBJECT(
                'version', 1, 'updatedAt', '2026-11-23T00:00:00Z',
                'id', 'generic-gstack-product-deliver', 'name', '交付汇总',
                'description', 'Codex 汇总最终需求、方案、审批决定和待办事项。',
                'executorId', 'codex', 'rules', JSON_ARRAY('generic-gstack-product-documents'),
                'skills', JSON_ARRAY(), 'mcpServers', JSON_ARRAY(),
                'prompt', CONCAT(
                    '人工验收通过后，核对 problem-framing.md、requirement.md、scope-review.md、design-review.md、design.md 和 review.md，将最终决策、验收状态、尚未解决的问题、已知限制和完整交付物清单写入 delivery.md。只总结文件中确有的内容，不将建议写成已批准决定，不写代码，不创建提交或 PR。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '### 输入', CONVERT(CHAR(10) USING utf8mb4), '- 任务需求：{{input}}', CONVERT(CHAR(10) USING utf8mb4), '- 仓库上下文：{{repository}}'
                )
            )
        ),
        'Rules', JSON_ARRAY(
            JSON_OBJECT(
                'id', 'generic-gstack-product-documents',
                'name', '需求与方案文档约束',
                'shared', TRUE,
                'priority', 100,
                'content', '本 SOP 只做需求分析和方案设计，不写或修改代码，不提交 Git、MR 或 PR。明确区分用户已确认的事实、仓库证据、推断、假设和待确认问题；没有仓库证据时不得编造现状接口、表结构或代码行为。未经人工审批不得把范围建议当作决定。不得伪造测试、性能或验收结果，不得把凭据或敏感信息写入产物。'
            )
        ),
        'Skills', JSON_ARRAY(
            JSON_OBJECT(
                'id', 'generic-gstack-office-hours',
                'name', 'gstack · Office Hours（问题探索）',
                'description', 'LoopForge 适配版，参考 gstack /office-hours；用于澄清真实问题、挑战前提并比较方案。',
                'content', CONCAT(
                    '# LoopForge 适配版：gstack /office-hours', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '来源：https://github.com/garrytan/gstack/blob/main/office-hours/SKILL.md。此处保留工作步骤并改写为 LoopForge 文档节点；不依赖 Claude 专属工具或 gstack 命令。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '## 工作步骤', CONVERT(CHAR(10) USING utf8mb4),
                    '1. 先复述目标和已知背景，区分用户提出的功能与其背后的实际问题。', CONVERT(CHAR(10) USING utf8mb4),
                    '2. 找出具体用户、当前替代做法、发生频率、造成的损失、为什么现在处理以及成功会是什么样。', CONVERT(CHAR(10) USING utf8mb4),
                    '3. 检查“不做会怎样”“是不是解决了真正的问题”“是否已有更简单的做法”等前提；对不确定之处写成问题，不擅自作结论。', CONVERT(CHAR(10) USING utf8mb4),
                    '4. 给出至少两个有实质区别的方向；说明各自收益、代价、风险和工作量，包含最小可行方向，并推荐一个符合用户目标的方向。', CONVERT(CHAR(10) USING utf8mb4),
                    '5. 将确认事实、推断、假设、待回答问题和推荐方向分开记录。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '## LoopForge 交互适配', CONVERT(CHAR(10) USING utf8mb4),
                    'Agent 节点不能像上游交互技能那样逐个等待用户回答。因此本节点把少量关键问题与方向写入 problem-framing.md，由紧接的人工审批节点等待用户确认。若审批人拒绝，应使用其意见重新澄清；不允许跳过人工确认继续定稿。'
                ),
                'files', JSON_OBJECT('LICENSE.gstack.txt', @gstack_mit_license)
            ),
            JSON_OBJECT(
                'id', 'generic-gstack-spec',
                'name', 'gstack · Spec（需求规格）',
                'description', 'LoopForge 适配版，参考 gstack /spec；把已确认方向整理为可执行、可验收的需求。',
                'content', CONCAT(
                    '# LoopForge 适配版：gstack /spec', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '来源：https://github.com/garrytan/gstack/blob/main/spec/SKILL.md。此处保留需求规格化步骤并改写为 LoopForge 产物，不创建 GitHub Issue 或调用上游脚本。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '## 规格内容', CONVERT(CHAR(10) USING utf8mb4),
                    '说明为什么要做、谁关心、当前状态与证据、目标和成功结果、功能范围、明确的非目标、用户场景、业务规则、优先级、可验证验收标准、依赖、风险、假设及待确认项。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '如果提供了代码仓库，先核对当前实现并引用可定位证据；没有仓库或证据时，明确标记未核实，不得描述虚构的现状。产品需求与技术设计分开写，验收标准应能由实现者检查。'
                ),
                'files', JSON_OBJECT('LICENSE.gstack.txt', @gstack_mit_license)
            ),
            JSON_OBJECT(
                'id', 'generic-gstack-plan-ceo-review',
                'name', 'gstack · Plan CEO Review（价值与范围）',
                'description', 'LoopForge 适配版，参考 gstack /plan-ceo-review；检查目标价值并帮助人选择范围。',
                'content', CONCAT(
                    '# LoopForge 适配版：gstack /plan-ceo-review', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '来源：https://github.com/garrytan/gstack/blob/main/plan-ceo-review/SKILL.md。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '## 评审步骤', CONVERT(CHAR(10) USING utf8mb4),
                    '冷读需求规格，检查目标是否连接到真实用户结果，当前问题是否足以支持投入，范围是否过大或过小。考虑扩展、选择性扩展、保持范围和缩小范围四种取舍模式。', CONVERT(CHAR(10) USING utf8mb4),
                    '对有意义的方案比较用户价值、交付时间、复杂度、风险、延后成本和可复用能力；给出明确推荐及其理由，并列出被放弃方案的原因。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '不要悄悄扩展范围，也不要把建议当成用户决定。把推荐交给后续人工审批；审批意见应成为本轮范围选择的依据。'
                ),
                'files', JSON_OBJECT('LICENSE.gstack.txt', @gstack_mit_license)
            ),
            JSON_OBJECT(
                'id', 'generic-gstack-plan-design-review',
                'name', 'gstack · Plan Design Review（交互设计）',
                'description', 'LoopForge 适配版，参考 gstack /plan-design-review；在实施前检查产品界面计划。',
                'content', CONCAT(
                    '# LoopForge 适配版：gstack /plan-design-review', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '来源：https://github.com/garrytan/gstack/blob/main/plan-design-review/SKILL.md。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '当范围包含用户界面时，检查信息架构、主要用户旅程、交互决策、加载/空/错误/成功/部分完成状态、响应式要求、键盘与读屏器等基础无障碍，以及需求是否有明确的验收办法。逐项指出缺少的决策和改进建议，供最终方案落实。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '若没有用户界面，记录 N/A 和原因即可。此节点审查计划，不访问或评价未实现的页面，不伪造截图或视觉验证。'
                ),
                'files', JSON_OBJECT('LICENSE.gstack.txt', @gstack_mit_license)
            ),
            JSON_OBJECT(
                'id', 'generic-gstack-plan-eng-review',
                'name', 'gstack · Plan Eng Review（工程方案）',
                'description', 'LoopForge 适配版，参考 gstack /plan-eng-review；把需求锁定为可实施的架构和验证计划。',
                'content', CONCAT(
                    '# LoopForge 适配版：gstack /plan-eng-review', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '来源：https://github.com/garrytan/gstack/blob/main/plan-eng-review/SKILL.md。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '基于已确认的需求和范围评审，明确实施方案、组件职责、数据流、关键状态、异常与恢复路径、接口和数据变化、权限与安全、性能与兼容性风险、测试矩阵、部署顺序及回滚办法。先挑战隐藏假设，再给出能执行的计划。', CONVERT(CHAR(10) USING utf8mb4), CONVERT(CHAR(10) USING utf8mb4),
                    '若有可读仓库，核对相邻实现并以文件位置为证；若没有仓库，只能给设计建议并标记假设，不得编造当前代码结构。这个技能只评审和编写方案，不编码、不运行发布操作。'
                ),
                'files', JSON_OBJECT('LICENSE.gstack.txt', @gstack_mit_license)
            )
        )
    ),
    UTC_TIMESTAMP()
);
