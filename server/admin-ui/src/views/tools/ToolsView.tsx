import { useTranslation } from "react-i18next"
import { useSearchParams } from "react-router-dom"
import { PageHeader } from "../../components/ui/page-header"
import { AppTabs, TabPanel } from "../../components/ui/tabs"
import McpServersPanel from "./McpServersPanel"
import SkillsPanel from "./SkillsPanel"

export default function ToolsView() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const tab = params.get("tab") === "skills" ? "skills" : "mcp"

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("tools.title")}
        description={t("tools.description")}
      />
      <AppTabs
        value={tab}
        onValueChange={(value) =>
          setParams(value === "skills" ? { tab: "skills" } : {}, {
            replace: true,
          })
        }
        tabs={[
          { value: "mcp", label: t("tools.mcpTab") },
          { value: "skills", label: t("tools.skillsTab") },
        ]}
      >
        <TabPanel value="mcp">
          <McpServersPanel />
        </TabPanel>
        <TabPanel value="skills">
          <SkillsPanel />
        </TabPanel>
      </AppTabs>
    </div>
  )
}
